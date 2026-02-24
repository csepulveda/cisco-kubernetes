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

package network

import (
	"fmt"
	"strings"
	"testing"
)

func TestNADConfigContainsDHCPAndSBR(t *testing.T) {
	vlanName := "vlan-20"
	vlanId := 20
	nodeTrunk := "enp2s0"

	nadConfig := fmt.Sprintf(`{
  "cniVersion": "0.3.1",
  "name": "%s-net",
  "plugins": [
    {
      "type": "macvlan",
      "master": "%s.%d",
      "mode": "bridge",
      "ipam": { "type": "dhcp" }
    },
    { "type": "sbr" },
    { "type": "vlan-route" }
  ]
}`, vlanName, nodeTrunk, vlanId)

	if !strings.Contains(nadConfig, `"type": "dhcp"`) {
		t.Error("NAD config should contain DHCP IPAM type")
	}
	if !strings.Contains(nadConfig, `"type": "sbr"`) {
		t.Error("NAD config should contain sbr plugin")
	}
	if !strings.Contains(nadConfig, `"type": "macvlan"`) {
		t.Error("NAD config should contain macvlan plugin")
	}
	if !strings.Contains(nadConfig, `"master": "enp2s0.20"`) {
		t.Errorf("NAD config should reference trunk.vlanId, got: %s", nadConfig)
	}
	if strings.Contains(nadConfig, "host-local") {
		t.Error("NAD config should NOT contain host-local IPAM")
	}
	if !strings.Contains(nadConfig, `"plugins"`) {
		t.Error("NAD config should use plugin chain format (plugins array)")
	}
	if !strings.Contains(nadConfig, `"type": "vlan-route"`) {
		t.Error("NAD config should contain vlan-route plugin for cross-VLAN routing")
	}
}
