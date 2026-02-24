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
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewRESTCONFClient(t *testing.T) {
	client := NewRESTCONFClient("192.168.1.1", 443, "admin", "cisco123")
	if client.baseURL != "https://192.168.1.1:443/restconf" {
		t.Errorf("unexpected baseURL: %s", client.baseURL)
	}
	if client.username != "admin" {
		t.Errorf("unexpected username: %s", client.username)
	}
}

func TestCreateACL_RequestFormat(t *testing.T) {
	var capturedBody map[string]interface{}
	var capturedPath string
	var capturedMethod string

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		capturedMethod = r.Method
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &capturedBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := &RESTCONFClient{
		baseURL:    server.URL + "/restconf",
		username:   "admin",
		password:   "cisco",
		httpClient: server.Client(),
	}

	config := ACLConfig{
		Name: "VLAN10_ACL",
		Entries: []ACLEntry{
			{
				Sequence:   10,
				Action:     "permit",
				Protocol:   "tcp",
				SourceIP:   "172.16.10.0",
				SourceMask: "0.0.0.255",
				DestIP:     "172.16.20.0",
				DestMask:   "0.0.0.255",
				DestPort:   5432,
			},
			{
				Sequence:   20,
				Action:     "permit",
				Protocol:   "ip",
				SourceIP:   "172.16.10.0",
				SourceMask: "0.0.0.255",
				DestIP:     "172.16.10.0",
				DestMask:   "0.0.0.255",
			},
			{
				Sequence:   30,
				Action:     "deny",
				Protocol:   "ip",
				SourceIP:   "172.16.10.0",
				SourceMask: "0.0.0.255",
				DestIP:     "172.16.20.0",
				DestMask:   "0.0.0.255",
			},
			{
				Sequence: 1000,
				Action:   "permit",
				Protocol: "ip",
				SourceIP: "any",
				DestIP:   "any",
			},
		},
	}

	err := client.CreateACL(config)
	if err != nil {
		t.Fatalf("CreateACL returned error: %v", err)
	}

	if capturedMethod != "PUT" {
		t.Errorf("expected PUT, got %s", capturedMethod)
	}

	if capturedPath != "/restconf/data/Cisco-IOS-XE-native:native/ip/access-list/extended=VLAN10_ACL" {
		t.Errorf("unexpected path: %s", capturedPath)
	}

	// Verify the body structure
	extended, ok := capturedBody["Cisco-IOS-XE-acl:extended"].(map[string]interface{})
	if !ok {
		t.Fatal("missing Cisco-IOS-XE-acl:extended in body")
	}

	if extended["name"] != "VLAN10_ACL" {
		t.Errorf("unexpected ACL name: %v", extended["name"])
	}

	rules, ok := extended["access-list-seq-rule"].([]interface{})
	if !ok {
		t.Fatal("missing access-list-seq-rule in body")
	}

	if len(rules) != 4 {
		t.Errorf("expected 4 rules, got %d", len(rules))
	}

	// Check first rule has permit tcp with port
	rule0 := rules[0].(map[string]interface{})
	if rule0["sequence"] != "10" {
		t.Errorf("expected sequence '10', got %v", rule0["sequence"])
	}
	aceRule0 := rule0["ace-rule"].(map[string]interface{})
	if aceRule0["action"] != "permit" {
		t.Errorf("expected permit, got %v", aceRule0["action"])
	}
	if aceRule0["protocol"] != "tcp" {
		t.Errorf("expected protocol tcp, got %v", aceRule0["protocol"])
	}
	if aceRule0["ipv4-address"] != "172.16.10.0" {
		t.Errorf("expected ipv4-address 172.16.10.0, got %v", aceRule0["ipv4-address"])
	}
	if aceRule0["dest-ipv4-address"] != "172.16.20.0" {
		t.Errorf("expected dest-ipv4-address 172.16.20.0, got %v", aceRule0["dest-ipv4-address"])
	}
	if aceRule0["dst-eq"].(float64) != 5432 {
		t.Errorf("expected dst-eq 5432, got %v", aceRule0["dst-eq"])
	}

	// Check last rule has "any" (source) and "dst-any" (destination)
	rule3 := rules[3].(map[string]interface{})
	aceRule3 := rule3["ace-rule"].(map[string]interface{})
	if _, ok := aceRule3["any"]; !ok {
		t.Error("expected 'any' for source any")
	}
	if _, ok := aceRule3["dst-any"]; !ok {
		t.Error("expected 'dst-any' for destination any")
	}
}

func TestCreateACL_Established(t *testing.T) {
	var capturedBody map[string]interface{}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &capturedBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := &RESTCONFClient{
		baseURL:    server.URL + "/restconf",
		username:   "admin",
		password:   "cisco",
		httpClient: server.Client(),
	}

	config := ACLConfig{
		Name: "VLAN20_ACL",
		Entries: []ACLEntry{
			{
				Sequence:    10,
				Action:      "permit",
				Protocol:    "tcp",
				SourceIP:    "172.16.20.0",
				SourceMask:  "0.0.0.255",
				DestIP:      "172.16.10.0",
				DestMask:    "0.0.0.255",
				Established: true,
			},
		},
	}

	err := client.CreateACL(config)
	if err != nil {
		t.Fatalf("CreateACL returned error: %v", err)
	}

	extended := capturedBody["Cisco-IOS-XE-acl:extended"].(map[string]interface{})
	rules := extended["access-list-seq-rule"].([]interface{})
	rule0 := rules[0].(map[string]interface{})
	aceRule := rule0["ace-rule"].(map[string]interface{})

	if _, ok := aceRule["established"]; !ok {
		t.Error("expected established field in ace-rule")
	}
}

func TestDeleteACL(t *testing.T) {
	var capturedPath string
	var capturedMethod string

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		capturedMethod = r.Method
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := &RESTCONFClient{
		baseURL:    server.URL + "/restconf",
		username:   "admin",
		password:   "cisco",
		httpClient: server.Client(),
	}

	err := client.DeleteACL("VLAN10_ACL")
	if err != nil {
		t.Fatalf("DeleteACL returned error: %v", err)
	}

	if capturedMethod != "DELETE" {
		t.Errorf("expected DELETE, got %s", capturedMethod)
	}

	if capturedPath != "/restconf/data/Cisco-IOS-XE-native:native/ip/access-list/extended=VLAN10_ACL" {
		t.Errorf("unexpected path: %s", capturedPath)
	}
}

func TestApplyACLToInterface(t *testing.T) {
	var capturedBody map[string]interface{}
	var capturedPath string

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.RawPath
		if capturedPath == "" {
			capturedPath = r.URL.Path
		}
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &capturedBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := &RESTCONFClient{
		baseURL:    server.URL + "/restconf",
		username:   "admin",
		password:   "cisco",
		httpClient: server.Client(),
	}

	err := client.ApplyACLToInterface("0/0/0.10", "VLAN10_ACL")
	if err != nil {
		t.Fatalf("ApplyACLToInterface returned error: %v", err)
	}

	expectedPath := "/restconf/data/Cisco-IOS-XE-native:native/interface/GigabitEthernet=0%2F0%2F0.10/ip/access-group"
	if capturedPath != expectedPath {
		t.Errorf("unexpected path: %s\nexpected: %s", capturedPath, expectedPath)
	}

	accessGroup, ok := capturedBody["Cisco-IOS-XE-native:access-group"].(map[string]interface{})
	if !ok {
		t.Fatal("missing Cisco-IOS-XE-native:access-group in body")
	}

	inGroup, ok := accessGroup["in"].(map[string]interface{})
	if !ok {
		t.Fatal("missing 'in' in access-group")
	}

	acl, ok := inGroup["acl"].(map[string]interface{})
	if !ok {
		t.Fatal("missing 'acl' in in-group")
	}

	if acl["acl-name"] != "VLAN10_ACL" {
		t.Errorf("unexpected acl-name: %v", acl["acl-name"])
	}
}

func TestCreateSubinterface_NATInside(t *testing.T) {
	var capturedBody map[string]interface{}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &capturedBody)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := &RESTCONFClient{
		baseURL:    server.URL + "/restconf",
		username:   "admin",
		password:   "cisco",
		httpClient: server.Client(),
	}

	config := SubinterfaceConfig{
		Name:       "0/0/0.10",
		VLANId:     10,
		IPAddress:  "172.16.10.1",
		SubnetMask: "255.255.255.0",
	}

	err := client.CreateSubinterface(config)
	if err != nil {
		t.Fatalf("CreateSubinterface returned error: %v", err)
	}

	ge := capturedBody["Cisco-IOS-XE-native:GigabitEthernet"].(map[string]interface{})
	ip := ge["ip"].(map[string]interface{})

	// Verify ip nat inside is present
	nat, ok := ip["Cisco-IOS-XE-nat:nat"].(map[string]interface{})
	if !ok {
		t.Fatal("missing Cisco-IOS-XE-nat:nat in ip config")
	}
	inside, ok := nat["inside"].([]interface{})
	if !ok {
		t.Fatal("missing 'inside' in nat config")
	}
	if len(inside) != 1 {
		t.Errorf("expected inside to have 1 element (nil), got %d", len(inside))
	}

	// Verify address is still present
	address := ip["address"].(map[string]interface{})
	primary := address["primary"].(map[string]interface{})
	if primary["address"] != "172.16.10.1" {
		t.Errorf("unexpected IP address: %v", primary["address"])
	}
}

func TestRemoveACLFromInterface(t *testing.T) {
	var capturedPath string
	var capturedMethod string

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.RawPath
		if capturedPath == "" {
			capturedPath = r.URL.Path
		}
		capturedMethod = r.Method
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := &RESTCONFClient{
		baseURL:    server.URL + "/restconf",
		username:   "admin",
		password:   "cisco",
		httpClient: server.Client(),
	}

	err := client.RemoveACLFromInterface("0/0/0.10")
	if err != nil {
		t.Fatalf("RemoveACLFromInterface returned error: %v", err)
	}

	if capturedMethod != "DELETE" {
		t.Errorf("expected DELETE, got %s", capturedMethod)
	}

	expectedPath := "/restconf/data/Cisco-IOS-XE-native:native/interface/GigabitEthernet=0%2F0%2F0.10/ip/access-group"
	if capturedPath != expectedPath {
		t.Errorf("unexpected path: %s\nexpected: %s", capturedPath, expectedPath)
	}
}
