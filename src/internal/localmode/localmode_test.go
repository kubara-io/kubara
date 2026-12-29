package localmode

import (
	"testing"

	"github.com/kubara-io/kubara/internal/config"
	"github.com/kubara-io/kubara/internal/service"
	"github.com/stretchr/testify/assert"
)

func TestApplyClusterProfileDisablesOAuth2ProxyForLocalMode(t *testing.T) {
	cluster := &config.Cluster{
		Services: service.Services{
			"cert-manager": {Status: service.StatusEnabled},
			"oauth2-proxy": {Status: service.StatusEnabled},
			"traefik":      {Status: service.StatusDisabled},
		},
	}
	ApplyClusterProfile(cluster, "local.example.test")
	ApplyClusterProfile(cluster, "local.example.test")

	assert.Equal(t, service.StatusEnabled, cluster.Services["cert-manager"].Status)
	assert.Equal(t, service.StatusDisabled, cluster.Services["oauth2-proxy"].Status)
	assert.Equal(t, service.StatusEnabled, cluster.Services["traefik"].Status)
	assert.Equal(t, "local.example.test", cluster.DNSName)
}

func TestApplyClusterProfileResetsGatewayRouting(t *testing.T) {
	cluster := &config.Cluster{
		Networking: config.ClusterNetworking{
			Type: config.NetworkingGateway,
			Gateway: &service.GatewayReference{
				Name:      "edge",
				Namespace: "networking",
			},
		},
		Services: service.Services{"example": {Networking: &service.Networking{
			Annotations: map[string]string{"example.com/key": "value"},
			Gateway:     &service.GatewayReference{Name: "private", Namespace: "internal"},
		}}},
	}
	ApplyClusterProfile(cluster, "local.example.test")
	assert.Equal(t, "traefik", cluster.Networking.Ingress.ClassName)
	assert.Nil(t, cluster.Networking.Gateway)
	assert.Nil(t, cluster.Services["example"].Networking.Gateway)
	assert.Equal(t, "value", cluster.Services["example"].Networking.Annotations["example.com/key"])
}

func TestApplyClusterProfilePreservesEnabledHeadlamp(t *testing.T) {
	enabledCluster := &config.Cluster{
		Services: service.Services{
			"headlamp": {
				Status: service.StatusEnabled,
				Networking: &service.Networking{
					Gateway: &service.GatewayReference{Name: "gw", Namespace: "ns"},
				},
			},
			"oauth2-proxy": {Status: service.StatusEnabled},
		},
	}
	ApplyClusterProfile(enabledCluster, "local.example.test")
	assert.Equal(t, service.StatusEnabled, enabledCluster.Services["headlamp"].Status)
	assert.Nil(t, enabledCluster.Services["headlamp"].Networking.Gateway)
	assert.Equal(t, service.StatusDisabled, enabledCluster.Services["oauth2-proxy"].Status)

	disabledCluster := &config.Cluster{
		Services: service.Services{
			"headlamp": {Status: service.StatusDisabled},
		},
	}
	ApplyClusterProfile(disabledCluster, "local.example.test")
	assert.Equal(t, service.StatusDisabled, disabledCluster.Services["headlamp"].Status)
}
