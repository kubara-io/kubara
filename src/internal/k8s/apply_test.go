package k8s

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
)

func newTestK8sClient(objects ...runtime.Object) *Client {
	scheme := runtime.NewScheme()
	dynClient := dynamicfake.NewSimpleDynamicClient(scheme, objects...)

	mapper := meta.NewDefaultRESTMapper([]schema.GroupVersion{
		{Group: "", Version: "v1"},
		{Group: "rbac.authorization.k8s.io", Version: "v1"},
	})
	mapper.Add(schema.GroupVersionKind{Group: "", Version: "v1", Kind: "ConfigMap"}, meta.RESTScopeNamespace)
	mapper.Add(schema.GroupVersionKind{Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRole"}, meta.RESTScopeRoot)

	return &Client{
		DynamicClient: dynClient,
		RESTMapper:    mapper,
	}
}

func TestDeleteObjectAndWait_UsesDefaultNamespace(t *testing.T) {
	ctx := context.Background()
	cmGVR := schema.GroupVersionResource{Group: "", Version: "v1", Resource: "configmaps"}

	inDefault := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "ConfigMap",
			"metadata": map[string]any{
				"name":      "hook-cm",
				"namespace": "default",
			},
		},
	}
	inFlux := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "ConfigMap",
			"metadata": map[string]any{
				"name":      "hook-cm",
				"namespace": "flux-system",
			},
		},
	}

	client := newTestK8sClient(inDefault, inFlux)

	objWithoutNS := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "ConfigMap",
			"metadata": map[string]any{
				"name": "hook-cm",
			},
		},
	}

	require.NoError(t, client.DeleteObjectAndWait(ctx, objWithoutNS, "flux-system"))

	_, err := client.DynamicClient.Resource(cmGVR).Namespace("flux-system").Get(ctx, "hook-cm", metav1.GetOptions{})
	assert.True(t, apierrors.IsNotFound(err), "expected object in defaultNamespace to be deleted")

	_, err = client.DynamicClient.Resource(cmGVR).Namespace("default").Get(ctx, "hook-cm", metav1.GetOptions{})
	assert.NoError(t, err, "expected unrelated object in default namespace to remain untouched")
}

func TestResourceInterfaceWithDefaultNamespace(t *testing.T) {
	ctx := context.Background()
	cmGVR := schema.GroupVersionResource{Group: "", Version: "v1", Resource: "configmaps"}
	crGVR := schema.GroupVersionResource{Group: "rbac.authorization.k8s.io", Version: "v1", Resource: "clusterroles"}

	client := newTestK8sClient(
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "v1", "kind": "ConfigMap",
			"metadata": map[string]any{"name": "cm-explicit", "namespace": "custom"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "v1", "kind": "ConfigMap",
			"metadata": map[string]any{"name": "cm-flux", "namespace": "flux-system"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "v1", "kind": "ConfigMap",
			"metadata": map[string]any{"name": "cm-default", "namespace": "default"},
		}},
		&unstructured.Unstructured{Object: map[string]any{
			"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRole",
			"metadata": map[string]any{"name": "cr-global"},
		}},
	)

	tests := []struct {
		name             string
		obj              *unstructured.Unstructured
		defaultNamespace string
		wantNamespace    string
		verify           func(t *testing.T)
	}{
		{
			name: "explicit namespace takes precedence over defaultNamespace",
			obj: &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": "v1", "kind": "ConfigMap",
				"metadata": map[string]any{"name": "cm-explicit", "namespace": "custom"},
			}},
			defaultNamespace: "flux-system",
			wantNamespace:    "custom",
			verify: func(t *testing.T) {
				_, err := client.DynamicClient.Resource(cmGVR).Namespace("custom").Get(ctx, "cm-explicit", metav1.GetOptions{})
				assert.True(t, apierrors.IsNotFound(err))
			},
		},
		{
			name: "empty metadata.namespace uses defaultNamespace",
			obj: &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": "v1", "kind": "ConfigMap",
				"metadata": map[string]any{"name": "cm-flux"},
			}},
			defaultNamespace: "flux-system",
			wantNamespace:    "flux-system",
			verify: func(t *testing.T) {
				_, err := client.DynamicClient.Resource(cmGVR).Namespace("flux-system").Get(ctx, "cm-flux", metav1.GetOptions{})
				assert.True(t, apierrors.IsNotFound(err))
			},
		},
		{
			name: "empty metadata.namespace and empty defaultNamespace falls back to default",
			obj: &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": "v1", "kind": "ConfigMap",
				"metadata": map[string]any{"name": "cm-default"},
			}},
			defaultNamespace: "",
			wantNamespace:    "default",
			verify: func(t *testing.T) {
				_, err := client.DynamicClient.Resource(cmGVR).Namespace("default").Get(ctx, "cm-default", metav1.GetOptions{})
				assert.True(t, apierrors.IsNotFound(err))
			},
		},
		{
			name: "cluster-scoped object ignores defaultNamespace",
			obj: &unstructured.Unstructured{Object: map[string]any{
				"apiVersion": "rbac.authorization.k8s.io/v1", "kind": "ClusterRole",
				"metadata": map[string]any{"name": "cr-global"},
			}},
			defaultNamespace: "flux-system",
			wantNamespace:    "",
			verify: func(t *testing.T) {
				_, err := client.DynamicClient.Resource(crGVR).Get(ctx, "cr-global", metav1.GetOptions{})
				assert.True(t, apierrors.IsNotFound(err))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dr, ns, err := client.resolveResourceInterface(tt.obj, tt.defaultNamespace)
			require.NoError(t, err)
			assert.Equal(t, tt.wantNamespace, ns)
			require.NoError(t, dr.Delete(ctx, tt.obj.GetName(), metav1.DeleteOptions{}))
			tt.verify(t)
		})
	}
}

func TestApplyAndDeleteErrorsIncludeResolvedNamespace(t *testing.T) {
	ctx := context.Background()
	objWithoutNS := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": "v1",
			"kind":       "ConfigMap",
			"metadata": map[string]any{
				"name": "hook-cm",
			},
		},
	}

	t.Run("ApplyObject error reports defaultNamespace", func(t *testing.T) {
		client := newTestK8sClient()
		fakeDyn := client.DynamicClient.(*dynamicfake.FakeDynamicClient)
		fakeDyn.PrependReactor("patch", "configmaps", func(action k8stesting.Action) (bool, runtime.Object, error) {
			assert.Equal(t, "flux-system", action.GetNamespace())
			return true, nil, errors.New("boom")
		})

		opts := DefaultApplyOptions()
		opts.DefaultNamespace = "flux-system"
		err := client.ApplyObject(ctx, objWithoutNS, opts)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"flux-system/hook-cm"`)
	})

	t.Run("DeleteObjectAndWait error reports defaultNamespace", func(t *testing.T) {
		client := newTestK8sClient()
		fakeDyn := client.DynamicClient.(*dynamicfake.FakeDynamicClient)
		fakeDyn.PrependReactor("delete", "configmaps", func(action k8stesting.Action) (bool, runtime.Object, error) {
			assert.Equal(t, "flux-system", action.GetNamespace())
			return true, nil, errors.New("boom")
		})

		err := client.DeleteObjectAndWait(ctx, objWithoutNS, "flux-system")
		require.Error(t, err)
		assert.Contains(t, err.Error(), `"flux-system/hook-cm"`)
	})
}
