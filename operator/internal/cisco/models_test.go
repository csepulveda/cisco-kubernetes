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

import "testing"

func TestSubnetToWildcard(t *testing.T) {
	tests := []struct {
		name     string
		mask     string
		expected string
	}{
		{"class C", "255.255.255.0", "0.0.0.255"},
		{"class B", "255.255.0.0", "0.0.255.255"},
		{"class A", "255.0.0.0", "0.255.255.255"},
		{"/25", "255.255.255.128", "0.0.0.127"},
		{"/26", "255.255.255.192", "0.0.0.63"},
		{"/27", "255.255.255.224", "0.0.0.31"},
		{"/28", "255.255.255.240", "0.0.0.15"},
		{"/30", "255.255.255.252", "0.0.0.3"},
		{"/32 host", "255.255.255.255", "0.0.0.0"},
		{"invalid string", "not-a-mask", "0.0.0.255"},
		{"too few octets", "255.255", "0.0.0.255"},
		{"empty string", "", "0.0.0.255"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := SubnetToWildcard(tt.mask)
			if result != tt.expected {
				t.Errorf("SubnetToWildcard(%q) = %q, want %q", tt.mask, result, tt.expected)
			}
		})
	}
}
