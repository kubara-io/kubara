package k8s

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestWaitForDeployment_ReturnsImmediatelyWhenAlreadyReady(t *testing.T) {
	replicas := int32(1)
	client := &Client{
		Clientset: fake.NewSimpleClientset(&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:       "source-controller",
				Namespace:  "flux-system",
				Generation: 2,
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
			},
			Status: appsv1.DeploymentStatus{
				ObservedGeneration: 2,
				UpdatedReplicas:    1,
				AvailableReplicas:  1,
			},
		}),
	}

	// Timeout is well below the 2s polling interval to verify the fast-path check.
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	require.NoError(t, client.WaitForDeployment(ctx, "flux-system", "source-controller"))
}

func TestWaitForDeployment_IncludesLastErrorOnTimeout(t *testing.T) {
	client := &Client{
		Clientset: fake.NewSimpleClientset(),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := client.WaitForDeployment(ctx, "flux-system", "missing-controller")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"flux-system/missing-controller"`)
	assert.Contains(t, err.Error(), "not found")
}

func TestWaitForDeployment_IncludesLastStatusOnTimeout(t *testing.T) {
	replicas := int32(2)
	client := &Client{
		Clientset: fake.NewSimpleClientset(&appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name:       "helm-controller",
				Namespace:  "flux-system",
				Generation: 3,
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
			},
			Status: appsv1.DeploymentStatus{
				ObservedGeneration: 3,
				UpdatedReplicas:    1,
				AvailableReplicas:  0,
			},
		}),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := client.WaitForDeployment(ctx, "flux-system", "helm-controller")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"flux-system/helm-controller"`)
	assert.Contains(t, err.Error(), "updated=1/2")
	assert.Contains(t, err.Error(), "available=0/2")
}
