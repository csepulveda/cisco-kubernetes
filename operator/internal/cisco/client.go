/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package cisco

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RESTCONFClient communicates with a Cisco IOS-XE router via RESTCONF.
type RESTCONFClient struct {
	baseURL    string
	username   string
	password   string
	httpClient *http.Client
}

// NewRESTCONFClient creates a new RESTCONF client for the given router.
func NewRESTCONFClient(host string, port int, username, password string) *RESTCONFClient {
	return &RESTCONFClient{
		baseURL:  fmt.Sprintf("https://%s:%d/restconf", host, port),
		username: username,
		password: password,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					InsecureSkipVerify: true, // Router uses self-signed cert
				},
				DisableKeepAlives: true, // Fresh connection per request — avoids EOF on stale connections
			},
		},
	}
}

// RouterInfo holds basic identification data retrieved from the router.
type RouterInfo struct {
	Hostname string
	Version  string
}

// GetRouterInfo queries the router's hostname and IOS-XE version via RESTCONF.
func (c *RESTCONFClient) GetRouterInfo() (*RouterInfo, error) {
	info := &RouterInfo{}

	// GET hostname
	hostnameURL := c.baseURL + "/data/Cisco-IOS-XE-native:native/hostname"
	body, err := c.doGet(hostnameURL)
	if err != nil {
		return nil, fmt.Errorf("failed to get hostname: %w", err)
	}
	var hostnameResp map[string]string
	if err := json.Unmarshal(body, &hostnameResp); err != nil {
		return nil, fmt.Errorf("failed to parse hostname response: %w", err)
	}
	info.Hostname = hostnameResp["Cisco-IOS-XE-native:hostname"]

	// GET version
	versionURL := c.baseURL + "/data/Cisco-IOS-XE-native:native/version"
	body, err = c.doGet(versionURL)
	if err != nil {
		return nil, fmt.Errorf("failed to get version: %w", err)
	}
	var versionResp map[string]string
	if err := json.Unmarshal(body, &versionResp); err != nil {
		return nil, fmt.Errorf("failed to parse version response: %w", err)
	}
	info.Version = versionResp["Cisco-IOS-XE-native:version"]

	return info, nil
}

// doGet performs an authenticated RESTCONF GET request and returns the response body.
func (c *RESTCONFClient) doGet(url string) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.username, c.password)
	req.Header.Set("Accept", "application/yang-data+json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("RESTCONF request to %s returned status %d", url, resp.StatusCode)
	}

	return io.ReadAll(resp.Body)
}

// doPut performs an authenticated RESTCONF PUT request with a JSON body.
func (c *RESTCONFClient) doPut(reqURL string, body interface{}) error {
	jsonData, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("failed to marshal request body: %w", err)
	}

	req, err := http.NewRequest("PUT", reqURL, bytes.NewReader(jsonData))
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.username, c.password)
	req.Header.Set("Content-Type", "application/yang-data+json")
	req.Header.Set("Accept", "application/yang-data+json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("RESTCONF PUT to %s returned status %d: %s", reqURL, resp.StatusCode, string(respBody))
	}

	return nil
}

// doDelete performs an authenticated RESTCONF DELETE request.
func (c *RESTCONFClient) doDelete(reqURL string) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt*2) * time.Second)
		}

		req, err := http.NewRequest("DELETE", reqURL, nil)
		if err != nil {
			return err
		}
		req.SetBasicAuth(c.username, c.password)
		req.Header.Set("Accept", "application/yang-data+json")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			// Retry on EOF / connection reset (router closed connection)
			if isTransientError(err) {
				continue
			}
			return err
		}
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusOK {
			return nil
		}

		// 404 on DELETE means resource already gone — treat as success
		if resp.StatusCode == http.StatusNotFound {
			return nil
		}

		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("RESTCONF DELETE to %s returned status %d: %s", reqURL, resp.StatusCode, string(respBody))
	}
	return fmt.Errorf("RESTCONF DELETE to %s failed after 3 attempts: %w", reqURL, lastErr)
}

// isTransientError checks if an error is a transient network error (EOF, connection reset).
func isTransientError(err error) bool {
	if err == nil {
		return false
	}
	errStr := err.Error()
	return strings.Contains(errStr, "EOF") ||
		strings.Contains(errStr, "connection reset") ||
		strings.Contains(errStr, "broken pipe")
}

// CreateSubinterface creates a dot1Q subinterface on the router via RESTCONF.
// Uses the Cisco-IOS-XE-native YANG model. The config.Name should be the short
// subinterface name (e.g. "0/0/0.10"), not the full "GigabitEthernet0/0/0.10".
func (c *RESTCONFClient) CreateSubinterface(config SubinterfaceConfig) error {
	encodedName := url.PathEscape(config.Name)
	reqURL := fmt.Sprintf("%s/data/Cisco-IOS-XE-native:native/interface/GigabitEthernet=%s", c.baseURL, encodedName)

	body := map[string]interface{}{
		"Cisco-IOS-XE-native:GigabitEthernet": map[string]interface{}{
			"name": config.Name,
			"encapsulation": map[string]interface{}{
				"dot1Q": map[string]int{"vlan-id": config.VLANId},
			},
			"ip": map[string]interface{}{
				"address": map[string]interface{}{
					"primary": map[string]string{
						"address": config.IPAddress,
						"mask":    config.SubnetMask,
					},
				},
				"Cisco-IOS-XE-nat:nat": map[string]interface{}{
					"inside": []interface{}{nil},
				},
			},
		},
	}

	return c.doPut(reqURL, body)
}

// DeleteSubinterface fully removes a subinterface from the router via RESTCONF.
// Uses ietf-interfaces which triggers "no interface" at IOS level (native DELETE
// only removes config data, leaving the interface in "deleted/down" state).
// The fullName should be e.g. "GigabitEthernet0/0/0.10".
func (c *RESTCONFClient) DeleteSubinterface(fullName string) error {
	encodedName := url.PathEscape(fullName)
	reqURL := fmt.Sprintf("%s/data/ietf-interfaces:interfaces/interface=%s", c.baseURL, encodedName)
	return c.doDelete(reqURL)
}

// CreateDHCPPool creates a DHCP pool on the router via RESTCONF.
func (c *RESTCONFClient) CreateDHCPPool(config DHCPPoolConfig) error {
	encodedName := url.PathEscape(config.PoolName)
	reqURL := fmt.Sprintf("%s/data/Cisco-IOS-XE-native:native/ip/dhcp/pool=%s", c.baseURL, encodedName)

	leaseHours := config.LeaseHours
	if leaseHours <= 0 {
		leaseHours = 12
	}

	body := map[string]interface{}{
		"Cisco-IOS-XE-dhcp:pool": map[string]interface{}{
			"id": config.PoolName,
			"network": map[string]interface{}{
				"primary-network": map[string]string{
					"number": config.Network,
					"mask":   config.Mask,
				},
			},
			"default-router": map[string]interface{}{"default-router-list": []string{config.DefaultRouter}},
			"dns-server":     map[string]interface{}{"dns-server-list": []string{config.DNSServer}},
			"lease": map[string]interface{}{
				"lease-value": map[string]int{"days": 0, "hours": leaseHours},
			},
		},
	}

	return c.doPut(reqURL, body)
}

// DeleteDHCPPool removes a DHCP pool from the router via RESTCONF.
func (c *RESTCONFClient) DeleteDHCPPool(poolName string) error {
	encodedName := url.PathEscape(poolName)
	reqURL := fmt.Sprintf("%s/data/Cisco-IOS-XE-native:native/ip/dhcp/pool=%s", c.baseURL, encodedName)
	return c.doDelete(reqURL)
}

// CreateACL creates or replaces an extended named ACL on the router via RESTCONF.
// Uses PUT for idempotent full-ACL replacement (rebuild strategy).
func (c *RESTCONFClient) CreateACL(config ACLConfig) error {
	encodedName := url.PathEscape(config.Name)
	reqURL := fmt.Sprintf("%s/data/Cisco-IOS-XE-native:native/ip/access-list/extended=%s",
		c.baseURL, encodedName)

	// Build the access-list-seq-rule array from ACLConfig entries.
	// Field names verified against IOS-XE 16.12 YANG model:
	//   source: "ipv4-address" + "mask", or "any": [null]
	//   dest:   "dest-ipv4-address" + "dest-mask", or "dst-any": [null]
	//   boolean leaves use [null] (YANG empty type)
	//   sequence is a string
	nullLeaf := []interface{}{nil}
	rules := make([]map[string]interface{}, 0, len(config.Entries))
	for _, entry := range config.Entries {
		aceRule := map[string]interface{}{
			"action":   entry.Action,
			"protocol": entry.Protocol,
		}

		// Source
		if entry.SourceIP == "any" {
			aceRule["any"] = nullLeaf
		} else {
			aceRule["ipv4-address"] = entry.SourceIP
			aceRule["mask"] = entry.SourceMask
		}

		// Destination
		if entry.DestIP == "any" {
			aceRule["dst-any"] = nullLeaf
		} else {
			aceRule["dest-ipv4-address"] = entry.DestIP
			aceRule["dest-mask"] = entry.DestMask
		}

		// Port (only for tcp/udp)
		if entry.DestPort > 0 && (entry.Protocol == "tcp" || entry.Protocol == "udp") {
			aceRule["dst-eq"] = entry.DestPort
		}

		// Established (only for tcp return traffic)
		if entry.Established && entry.Protocol == "tcp" {
			aceRule["established"] = nullLeaf
		}

		rule := map[string]interface{}{
			"sequence": fmt.Sprintf("%d", entry.Sequence),
			"ace-rule": aceRule,
		}
		rules = append(rules, rule)
	}

	body := map[string]interface{}{
		"Cisco-IOS-XE-acl:extended": map[string]interface{}{
			"name":                 config.Name,
			"access-list-seq-rule": rules,
		},
	}

	return c.doPut(reqURL, body)
}

// DeleteACL removes an extended named ACL from the router via RESTCONF.
func (c *RESTCONFClient) DeleteACL(aclName string) error {
	encodedName := url.PathEscape(aclName)
	reqURL := fmt.Sprintf("%s/data/Cisco-IOS-XE-native:native/ip/access-list/extended=%s",
		c.baseURL, encodedName)
	return c.doDelete(reqURL)
}

// ApplyACLToInterface applies an ACL as inbound filter on a GigabitEthernet subinterface.
// shortName is e.g. "0/0/0.10".
func (c *RESTCONFClient) ApplyACLToInterface(shortName, aclName string) error {
	encodedName := url.PathEscape(shortName)
	reqURL := fmt.Sprintf("%s/data/Cisco-IOS-XE-native:native/interface/GigabitEthernet=%s/ip/access-group",
		c.baseURL, encodedName)

	body := map[string]interface{}{
		"Cisco-IOS-XE-native:access-group": map[string]interface{}{
			"in": map[string]interface{}{
				"acl": map[string]interface{}{
					"acl-name": aclName,
					"in":       []interface{}{nil},
				},
			},
		},
	}

	return c.doPut(reqURL, body)
}

// CreateDHCPExcludedAddress excludes an address range from DHCP allocation on the router.
// Used to prevent the router from assigning gateway IPs to DHCP clients.
// If lowAddr == highAddr, only a single address is excluded.
func (c *RESTCONFClient) CreateDHCPExcludedAddress(lowAddr, highAddr string) error {
	encodedAddr := url.PathEscape(lowAddr)
	reqURL := fmt.Sprintf("%s/data/Cisco-IOS-XE-native:native/ip/dhcp/excluded-address=%s",
		c.baseURL, encodedAddr)

	body := map[string]interface{}{
		"Cisco-IOS-XE-dhcp:excluded-address": map[string]interface{}{
			"low-address": lowAddr,
		},
	}

	if lowAddr != highAddr {
		body["Cisco-IOS-XE-dhcp:excluded-address"].(map[string]interface{})["high-address"] = highAddr
	}

	return c.doPut(reqURL, body)
}

// RemoveACLFromInterface removes the inbound ACL from a GigabitEthernet subinterface.
// shortName is e.g. "0/0/0.10".
func (c *RESTCONFClient) RemoveACLFromInterface(shortName string) error {
	encodedName := url.PathEscape(shortName)
	reqURL := fmt.Sprintf("%s/data/Cisco-IOS-XE-native:native/interface/GigabitEthernet=%s/ip/access-group",
		c.baseURL, encodedName)
	return c.doDelete(reqURL)
}
