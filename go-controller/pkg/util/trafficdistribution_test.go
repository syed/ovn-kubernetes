// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package util

import (
	"testing"

	"github.com/stretchr/testify/assert"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/utils/ptr"
)

func Test_ServiceHasTrafficDistributionPreferSameZone(t *testing.T) {
	tests := []struct {
		name     string
		service  *corev1.Service
		expected bool
	}{
		{
			name:     "nil trafficDistribution",
			service:  &corev1.Service{},
			expected: false,
		},
		{
			name: "PreferSameZone",
			service: &corev1.Service{
				Spec: corev1.ServiceSpec{
					TrafficDistribution: ptr.To(corev1.ServiceTrafficDistributionPreferSameZone),
				},
			},
			expected: true,
		},
		{
			name: "PreferClose (deprecated alias)",
			service: &corev1.Service{
				Spec: corev1.ServiceSpec{
					TrafficDistribution: ptr.To(corev1.ServiceTrafficDistributionPreferClose),
				},
			},
			expected: true,
		},
		{
			name: "PreferSameNode should not match",
			service: &corev1.Service{
				Spec: corev1.ServiceSpec{
					TrafficDistribution: ptr.To(corev1.ServiceTrafficDistributionPreferSameNode),
				},
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, ServiceHasTrafficDistributionPreferSameZone(tt.service))
		})
	}
}

func Test_ServiceHasTrafficDistributionPreferSameNode(t *testing.T) {
	tests := []struct {
		name     string
		service  *corev1.Service
		expected bool
	}{
		{
			name:     "nil trafficDistribution",
			service:  &corev1.Service{},
			expected: false,
		},
		{
			name: "PreferSameNode",
			service: &corev1.Service{
				Spec: corev1.ServiceSpec{
					TrafficDistribution: ptr.To(corev1.ServiceTrafficDistributionPreferSameNode),
				},
			},
			expected: true,
		},
		{
			name: "PreferSameZone should not match",
			service: &corev1.Service{
				Spec: corev1.ServiceSpec{
					TrafficDistribution: ptr.To(corev1.ServiceTrafficDistributionPreferSameZone),
				},
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, ServiceHasTrafficDistributionPreferSameNode(tt.service))
		})
	}
}

func Test_groupEndpointsByZoneHint(t *testing.T) {
	tests := []struct {
		name      string
		endpoints []discoveryv1.Endpoint
		expected  map[string]int
	}{
		{
			name: "endpoints with zone hints",
			endpoints: []discoveryv1.Endpoint{
				{
					Addresses: []string{"10.0.0.1"},
					Hints:     &discoveryv1.EndpointHints{ForZones: []discoveryv1.ForZone{{Name: "zone-1"}}},
				},
				{
					Addresses: []string{"10.0.0.2"},
					Hints:     &discoveryv1.EndpointHints{ForZones: []discoveryv1.ForZone{{Name: "zone-1"}}},
				},
				{
					Addresses: []string{"10.0.0.3"},
					Hints:     &discoveryv1.EndpointHints{ForZones: []discoveryv1.ForZone{{Name: "zone-2"}}},
				},
			},
			expected: map[string]int{"zone-1": 2, "zone-2": 1},
		},
		{
			name: "endpoints without hints are skipped",
			endpoints: []discoveryv1.Endpoint{
				{Addresses: []string{"10.0.0.1"}},
				{
					Addresses: []string{"10.0.0.2"},
					Hints:     &discoveryv1.EndpointHints{ForZones: []discoveryv1.ForZone{{Name: "zone-1"}}},
				},
			},
			expected: map[string]int{"zone-1": 1},
		},
		{
			name: "endpoint with multiple zone hints appears in each zone",
			endpoints: []discoveryv1.Endpoint{
				{
					Addresses: []string{"10.0.0.1"},
					Hints:     &discoveryv1.EndpointHints{ForZones: []discoveryv1.ForZone{{Name: "zone-1"}, {Name: "zone-2"}}},
				},
			},
			expected: map[string]int{"zone-1": 1, "zone-2": 1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := groupEndpointsByZoneHint(tt.endpoints)
			for zone, expectedCount := range tt.expected {
				assert.Len(t, result[zone], expectedCount, "zone %s", zone)
			}
			assert.Len(t, result, len(tt.expected))
		})
	}
}

func Test_GetZoneHintEndpointsForService(t *testing.T) {
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "test-svc", Namespace: "test-ns"},
		Spec: corev1.ServiceSpec{
			Ports: []corev1.ServicePort{
				{Name: "http", Protocol: corev1.ProtocolTCP, Port: 80},
			},
		},
	}

	endpointSlices := []*discoveryv1.EndpointSlice{
		{
			ObjectMeta:  metav1.ObjectMeta{Name: "test-svc-abc", Namespace: "test-ns"},
			AddressType: discoveryv1.AddressTypeIPv4,
			Ports:       []discoveryv1.EndpointPort{{Name: ptr.To("http"), Protocol: ptr.To(corev1.ProtocolTCP), Port: ptr.To(int32(8080))}},
			Endpoints: []discoveryv1.Endpoint{
				{
					Addresses:  []string{"10.0.0.1"},
					Conditions: discoveryv1.EndpointConditions{Ready: ptr.To(true)},
					NodeName:   ptr.To("node-a"),
					Zone:       ptr.To("zone-1"),
					Hints:      &discoveryv1.EndpointHints{ForZones: []discoveryv1.ForZone{{Name: "zone-1"}}},
				},
				{
					Addresses:  []string{"10.0.0.2"},
					Conditions: discoveryv1.EndpointConditions{Ready: ptr.To(true)},
					NodeName:   ptr.To("node-b"),
					Zone:       ptr.To("zone-2"),
					Hints:      &discoveryv1.EndpointHints{ForZones: []discoveryv1.ForZone{{Name: "zone-2"}}},
				},
			},
		},
	}

	zoneEps := GetZoneHintEndpointsForService(endpointSlices, service)

	portKey := "TCP/http"
	assert.Contains(t, zoneEps, portKey)
	assert.Contains(t, zoneEps[portKey], "zone-1")
	assert.Contains(t, zoneEps[portKey], "zone-2")
	assert.Equal(t, []string{"10.0.0.1"}, zoneEps[portKey]["zone-1"][0].V4IPs)
	assert.Equal(t, []string{"10.0.0.2"}, zoneEps[portKey]["zone-2"][0].V4IPs)
}

func Test_GetNodeHintEndpointsForService(t *testing.T) {
	service := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "test-svc", Namespace: "test-ns"},
		Spec: corev1.ServiceSpec{
			Ports: []corev1.ServicePort{
				{Name: "http", Protocol: corev1.ProtocolTCP, Port: 80},
			},
		},
	}

	endpointSlices := []*discoveryv1.EndpointSlice{
		{
			ObjectMeta:  metav1.ObjectMeta{Name: "test-svc-abc", Namespace: "test-ns"},
			AddressType: discoveryv1.AddressTypeIPv4,
			Ports:       []discoveryv1.EndpointPort{{Name: ptr.To("http"), Protocol: ptr.To(corev1.ProtocolTCP), Port: ptr.To(int32(8080))}},
			Endpoints: []discoveryv1.Endpoint{
				{
					Addresses:  []string{"10.0.0.1"},
					Conditions: discoveryv1.EndpointConditions{Ready: ptr.To(true)},
					NodeName:   ptr.To("node-a"),
					Hints:      &discoveryv1.EndpointHints{ForNodes: []discoveryv1.ForNode{{Name: "node-a"}}},
				},
				{
					Addresses:  []string{"10.0.0.2"},
					Conditions: discoveryv1.EndpointConditions{Ready: ptr.To(true)},
					NodeName:   ptr.To("node-b"),
					Hints:      &discoveryv1.EndpointHints{ForNodes: []discoveryv1.ForNode{{Name: "node-b"}}},
				},
			},
		},
	}

	nodes := sets.New[string]("node-a", "node-b")
	nodeEps := GetNodeHintEndpointsForService(endpointSlices, service, nodes)

	portKey := "TCP/http"
	assert.Contains(t, nodeEps, portKey)
	assert.Contains(t, nodeEps[portKey], "node-a")
	assert.Contains(t, nodeEps[portKey], "node-b")
	assert.Equal(t, []string{"10.0.0.1"}, nodeEps[portKey]["node-a"][0].V4IPs)
	assert.Equal(t, []string{"10.0.0.2"}, nodeEps[portKey]["node-b"][0].V4IPs)
}
