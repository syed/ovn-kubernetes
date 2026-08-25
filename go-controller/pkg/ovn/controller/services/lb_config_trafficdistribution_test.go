// SPDX-FileCopyrightText: Copyright The OVN-Kubernetes Contributors
// SPDX-License-Identifier: Apache-2.0

package services

import (
	"fmt"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	globalconfig "github.com/ovn-kubernetes/ovn-kubernetes/go-controller/pkg/config"
	"github.com/ovn-kubernetes/ovn-kubernetes/go-controller/pkg/util"
)

func Test_buildPerNodeLBs_PreferSameZone(t *testing.T) {
	oldGwMode := globalconfig.Gateway.Mode
	oldIPv4Mode := globalconfig.IPv4Mode
	defer func() {
		globalconfig.Gateway.Mode = oldGwMode
		globalconfig.IPv4Mode = oldIPv4Mode
	}()
	globalconfig.IPv4Mode = true

	name := "test-service"
	namespace := "test-ns"

	defaultService := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: corev1.ServiceSpec{
			Type:                corev1.ServiceTypeClusterIP,
			TrafficDistribution: ptr.To(corev1.ServiceTrafficDistributionPreferSameZone),
		},
	}

	// 3 nodes across 2 zones
	defaultNodes := []nodeInfo{
		{
			name:              nodeA,
			hostAddresses:     []net.IP{net.ParseIP("10.0.0.1")},
			gatewayRouterName: "gr-node-a",
			switchName:        "switch-node-a",
			topologyZone:      "zone-1",
		},
		{
			name:              nodeB,
			hostAddresses:     []net.IP{net.ParseIP("10.0.0.2")},
			gatewayRouterName: "gr-node-b",
			switchName:        "switch-node-b",
			topologyZone:      "zone-1",
		},
		{
			name:              "node-c",
			hostAddresses:     []net.IP{net.ParseIP("10.0.0.3")},
			gatewayRouterName: "gr-node-c",
			switchName:        "switch-node-c",
			topologyZone:      "zone-2",
		},
	}

	defaultExternalIDs := map[string]string{
		"k8s.ovn.org/kind":  "Service",
		"k8s.ovn.org/owner": fmt.Sprintf("%s/%s", namespace, name),
	}
	defaultOpts := LBOpts{Reject: true}

	tc := []struct {
		name     string
		service  *corev1.Service
		configs  []lbConfig
		expected []LB
	}{
		{
			name:    "PreferSameZone: endpoints in both zones, each node gets zone-local endpoints on switch",
			service: defaultService,
			configs: []lbConfig{
				{
					vips:     []string{"192.168.1.1"},
					protocol: corev1.ProtocolTCP,
					inport:   80,
					clusterEndpoints: util.LBEndpoints{{
						V4IPs: []string{"10.128.0.2", "10.128.1.2", "10.128.2.2"},
						Port:  8080,
					}},
					preferSameZone: true,
					zoneHintEndpoints: map[string]util.LBEndpoints{
						"zone-1": {{V4IPs: []string{"10.128.0.2", "10.128.1.2"}, Port: 8080}},
						"zone-2": {{V4IPs: []string{"10.128.2.2"}, Port: 8080}},
					},
				},
			},
			expected: []LB{
				{
					Name:        "Service_test-ns/test-service_TCP_node_router_node-a_merged",
					ExternalIDs: defaultExternalIDs,
					Routers:     []string{"gr-node-a", "gr-node-b", "gr-node-c"},
					Protocol:    "TCP",
					Rules: []LBRule{
						{
							Source:  Addr{"192.168.1.1", 80, nil},
							Targets: []Addr{{"10.128.0.2", 8080, nil}, {"10.128.1.2", 8080, nil}, {"10.128.2.2", 8080, nil}},
						},
					},
					Opts: defaultOpts,
				},
				{
					Name:        "Service_test-ns/test-service_TCP_node_switch_node-a_merged",
					ExternalIDs: defaultExternalIDs,
					Switches:    []string{"switch-node-a", "switch-node-b"},
					Protocol:    "TCP",
					Rules: []LBRule{
						{
							Source:  Addr{"192.168.1.1", 80, nil},
							Targets: []Addr{{"10.128.0.2", 8080, nil}, {"10.128.1.2", 8080, nil}},
						},
					},
					Opts: defaultOpts,
				},
				{
					Name:        "Service_test-ns/test-service_TCP_node_switch_node-c",
					ExternalIDs: defaultExternalIDs,
					Switches:    []string{"switch-node-c"},
					Protocol:    "TCP",
					Rules: []LBRule{
						{
							Source:  Addr{"192.168.1.1", 80, nil},
							Targets: []Addr{{"10.128.2.2", 8080, nil}},
						},
					},
					Opts: defaultOpts,
				},
			},
		},
		{
			name:    "PreferSameZone fallback: no endpoints in zone-2, node-c falls back to all endpoints",
			service: defaultService,
			configs: []lbConfig{
				{
					vips:     []string{"192.168.1.1"},
					protocol: corev1.ProtocolTCP,
					inport:   80,
					clusterEndpoints: util.LBEndpoints{{
						V4IPs: []string{"10.128.0.2", "10.128.1.2"},
						Port:  8080,
					}},
					preferSameZone: true,
					zoneHintEndpoints: map[string]util.LBEndpoints{
						"zone-1": {{V4IPs: []string{"10.128.0.2", "10.128.1.2"}, Port: 8080}},
					},
				},
			},
			expected: []LB{
				{
					Name:        "Service_test-ns/test-service_TCP_node_router+switch_node-a_merged",
					ExternalIDs: defaultExternalIDs,
					Routers:     []string{"gr-node-a", "gr-node-b", "gr-node-c"},
					Switches:    []string{"switch-node-a", "switch-node-b", "switch-node-c"},
					Protocol:    "TCP",
					Rules: []LBRule{
						{
							Source:  Addr{"192.168.1.1", 80, nil},
							Targets: []Addr{{"10.128.0.2", 8080, nil}, {"10.128.1.2", 8080, nil}},
						},
					},
					Opts: defaultOpts,
				},
			},
		},
	}

	for i, tt := range tc {
		t.Run(fmt.Sprintf("%d_%s", i, tt.name), func(t *testing.T) {
			globalconfig.Gateway.Mode = globalconfig.GatewayModeShared
			actual := buildPerNodeLBs(tt.service, tt.configs, defaultNodes, &util.DefaultNetInfo{})
			assert.Equal(t, tt.expected, actual, "shared gateway mode not as expected")

			globalconfig.Gateway.Mode = globalconfig.GatewayModeLocal
			actual = buildPerNodeLBs(tt.service, tt.configs, defaultNodes, &util.DefaultNetInfo{})
			assert.Equal(t, tt.expected, actual, "local gateway mode not as expected")
		})
	}
}

func Test_buildPerNodeLBs_PreferSameNode(t *testing.T) {
	oldGwMode := globalconfig.Gateway.Mode
	oldIPv4Mode := globalconfig.IPv4Mode
	defer func() {
		globalconfig.Gateway.Mode = oldGwMode
		globalconfig.IPv4Mode = oldIPv4Mode
	}()
	globalconfig.IPv4Mode = true

	name := "test-service"
	namespace := "test-ns"

	defaultService := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: corev1.ServiceSpec{
			Type:                corev1.ServiceTypeClusterIP,
			TrafficDistribution: ptr.To(corev1.ServiceTrafficDistributionPreferSameNode),
		},
	}

	defaultNodes := []nodeInfo{
		{
			name:              nodeA,
			hostAddresses:     []net.IP{net.ParseIP("10.0.0.1")},
			gatewayRouterName: "gr-node-a",
			switchName:        "switch-node-a",
		},
		{
			name:              nodeB,
			hostAddresses:     []net.IP{net.ParseIP("10.0.0.2")},
			gatewayRouterName: "gr-node-b",
			switchName:        "switch-node-b",
		},
	}

	defaultExternalIDs := map[string]string{
		"k8s.ovn.org/kind":  "Service",
		"k8s.ovn.org/owner": fmt.Sprintf("%s/%s", namespace, name),
	}
	defaultOpts := LBOpts{Reject: true}

	tc := []struct {
		name     string
		service  *corev1.Service
		configs  []lbConfig
		expected []LB
	}{
		{
			name:    "PreferSameNode: each node gets its hinted endpoint on switch",
			service: defaultService,
			configs: []lbConfig{
				{
					vips:     []string{"192.168.1.1"},
					protocol: corev1.ProtocolTCP,
					inport:   80,
					clusterEndpoints: util.LBEndpoints{{
						V4IPs: []string{"10.128.0.2", "10.128.1.2"},
						Port:  8080,
					}},
					preferSameNode: true,
					nodeHintEndpoints: map[string]util.LBEndpoints{
						nodeA: {{V4IPs: []string{"10.128.0.2"}, Port: 8080}},
						nodeB: {{V4IPs: []string{"10.128.1.2"}, Port: 8080}},
					},
				},
			},
			expected: []LB{
				{
					Name:        "Service_test-ns/test-service_TCP_node_router_node-a_merged",
					ExternalIDs: defaultExternalIDs,
					Routers:     []string{"gr-node-a", "gr-node-b"},
					Protocol:    "TCP",
					Rules: []LBRule{
						{
							Source:  Addr{"192.168.1.1", 80, nil},
							Targets: []Addr{{"10.128.0.2", 8080, nil}, {"10.128.1.2", 8080, nil}},
						},
					},
					Opts: defaultOpts,
				},
				{
					Name:        "Service_test-ns/test-service_TCP_node_switch_node-a",
					ExternalIDs: defaultExternalIDs,
					Switches:    []string{"switch-node-a"},
					Protocol:    "TCP",
					Rules: []LBRule{
						{
							Source:  Addr{"192.168.1.1", 80, nil},
							Targets: []Addr{{"10.128.0.2", 8080, nil}},
						},
					},
					Opts: defaultOpts,
				},
				{
					Name:        "Service_test-ns/test-service_TCP_node_switch_node-b",
					ExternalIDs: defaultExternalIDs,
					Switches:    []string{"switch-node-b"},
					Protocol:    "TCP",
					Rules: []LBRule{
						{
							Source:  Addr{"192.168.1.1", 80, nil},
							Targets: []Addr{{"10.128.1.2", 8080, nil}},
						},
					},
					Opts: defaultOpts,
				},
			},
		},
		{
			name:    "PreferSameNode fallback: node-b has no hinted endpoints, falls back to all",
			service: defaultService,
			configs: []lbConfig{
				{
					vips:     []string{"192.168.1.1"},
					protocol: corev1.ProtocolTCP,
					inport:   80,
					clusterEndpoints: util.LBEndpoints{{
						V4IPs: []string{"10.128.0.2"},
						Port:  8080,
					}},
					preferSameNode: true,
					nodeHintEndpoints: map[string]util.LBEndpoints{
						nodeA: {{V4IPs: []string{"10.128.0.2"}, Port: 8080}},
					},
				},
			},
			expected: []LB{
				{
					Name:        "Service_test-ns/test-service_TCP_node_router+switch_node-a_merged",
					ExternalIDs: defaultExternalIDs,
					Routers:     []string{"gr-node-a", "gr-node-b"},
					Switches:    []string{"switch-node-a", "switch-node-b"},
					Protocol:    "TCP",
					Rules: []LBRule{
						{
							Source:  Addr{"192.168.1.1", 80, nil},
							Targets: []Addr{{"10.128.0.2", 8080, nil}},
						},
					},
					Opts: defaultOpts,
				},
			},
		},
	}

	for i, tt := range tc {
		t.Run(fmt.Sprintf("%d_%s", i, tt.name), func(t *testing.T) {
			globalconfig.Gateway.Mode = globalconfig.GatewayModeShared
			actual := buildPerNodeLBs(tt.service, tt.configs, defaultNodes, &util.DefaultNetInfo{})
			assert.Equal(t, tt.expected, actual, "shared gateway mode not as expected")

			globalconfig.Gateway.Mode = globalconfig.GatewayModeLocal
			actual = buildPerNodeLBs(tt.service, tt.configs, defaultNodes, &util.DefaultNetInfo{})
			assert.Equal(t, tt.expected, actual, "local gateway mode not as expected")
		})
	}
}
