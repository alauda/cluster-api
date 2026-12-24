package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	coord "code.alauda.io/acp/library/acp-platform-lib/pkg/controlplane/coordination"
	configv1 "code.alauda.io/acp/library/platform-apis/config/v1"
	cpv1alpha1 "code.alauda.io/acp/library/platform-apis/controlplane/v1alpha1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/cluster-api/controllers/clustercache"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// WorkloadRuntimeClient is deliberately a request-scoped API. It exposes no watch method,
// so the KCP controller cannot accidentally create a long-lived APIServer watch.
type WorkloadRuntimeClient interface {
	GetAPIServer(ctx context.Context) (*configv1.APIServer, error)
	GetRevision(ctx context.Context, name string) (*cpv1alpha1.ControlPlaneRevision, error)
	GetMaterialSecretMeta(ctx context.Context, name string) (uid string, exists bool, err error)
	GetLockLease(ctx context.Context) (*coordinationv1.Lease, error)
	GetClusterState(ctx context.Context) (coord.ClusterState, error)
	CreateOrUpdateLockLease(ctx context.Context, lease *coordinationv1.Lease) (*coordinationv1.Lease, error)
	GetNode(ctx context.Context, name string) (*corev1.Node, error)
	DeleteBootstrapIdentity(ctx context.Context, machineName string) error
}

type clusterCacheClient struct {
	cache   clustercache.ClusterCache
	cluster client.ObjectKey
}

// NewClusterCacheRuntimeClient returns an on-demand client backed by ClusterCache.
func NewClusterCacheRuntimeClient(cache clustercache.ClusterCache, cluster client.ObjectKey) WorkloadRuntimeClient {
	return &clusterCacheClient{cache: cache, cluster: cluster}
}

func (c *clusterCacheClient) getClient(ctx context.Context) (client.Client, error) {
	if c == nil || c.cache == nil {
		return nil, fmt.Errorf("cluster cache is not configured")
	}
	return c.cache.GetClient(ctx, c.cluster)
}

func (c *clusterCacheClient) GetAPIServer(ctx context.Context) (*configv1.APIServer, error) {
	cl, err := c.getClient(ctx)
	if err != nil {
		return nil, err
	}
	out := &configv1.APIServer{}
	if err := cl.Get(ctx, client.ObjectKey{Name: configv1.APIServerName}, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *clusterCacheClient) GetRevision(ctx context.Context, name string) (*cpv1alpha1.ControlPlaneRevision, error) {
	cl, err := c.getClient(ctx)
	if err != nil {
		return nil, err
	}
	out := &cpv1alpha1.ControlPlaneRevision{}
	if err := cl.Get(ctx, client.ObjectKey{Namespace: cpv1alpha1.ControlPlaneNamespace, Name: name}, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *clusterCacheClient) GetMaterialSecretMeta(ctx context.Context, name string) (string, bool, error) {
	cl, err := c.getClient(ctx)
	if err != nil {
		return "", false, err
	}
	secret := &corev1.Secret{}
	err = cl.Get(ctx, client.ObjectKey{Namespace: cpv1alpha1.ControlPlaneNamespace, Name: name}, secret)
	if apierrors.IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(secret.UID), true, nil
}

func (c *clusterCacheClient) GetLockLease(ctx context.Context) (*coordinationv1.Lease, error) {
	cl, err := c.getClient(ctx)
	if err != nil {
		return nil, err
	}
	lease := &coordinationv1.Lease{}
	err = cl.Get(ctx, client.ObjectKey{Namespace: cpv1alpha1.ControlPlaneNamespace, Name: coord.LockLeaseName}, lease)
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return lease, nil
}

func (c *clusterCacheClient) CreateOrUpdateLockLease(ctx context.Context, lease *coordinationv1.Lease) (*coordinationv1.Lease, error) {
	if lease == nil {
		return nil, fmt.Errorf("lease must not be nil")
	}
	cl, err := c.getClient(ctx)
	if err != nil {
		return nil, err
	}
	lease = lease.DeepCopy()
	lease.Namespace = cpv1alpha1.ControlPlaneNamespace
	lease.Name = coord.LockLeaseName
	if lease.CreationTimestamp.IsZero() && lease.ResourceVersion == "" {
		if err := cl.Create(ctx, lease); err == nil || !apierrors.IsAlreadyExists(err) {
			return lease, err
		}
		current := &coordinationv1.Lease{}
		if err := cl.Get(ctx, client.ObjectKeyFromObject(lease), current); err != nil {
			return nil, err
		}
		lease.ResourceVersion = current.ResourceVersion
	}
	if err := cl.Update(ctx, lease); err != nil {
		return nil, err
	}
	return lease, nil
}

func (c *clusterCacheClient) GetNode(ctx context.Context, name string) (*corev1.Node, error) {
	cl, err := c.getClient(ctx)
	if err != nil {
		return nil, err
	}
	node := &corev1.Node{}
	if err := cl.Get(ctx, client.ObjectKey{Name: name}, node); err != nil {
		return nil, err
	}
	return node, nil
}

func (c *clusterCacheClient) GetClusterState(ctx context.Context) (coord.ClusterState, error) {
	cl, err := c.getClient(ctx)
	if err != nil {
		return coord.ClusterState{}, err
	}
	cm := &corev1.ConfigMap{}
	if err := cl.Get(ctx, client.ObjectKey{Namespace: cpv1alpha1.ControlPlaneNamespace, Name: coord.StateConfigMapName}, cm); err != nil {
		return coord.ClusterState{}, err
	}
	return coord.DecodeClusterState(cm)
}

func (c *clusterCacheClient) DeleteBootstrapIdentity(ctx context.Context, machineName string) error {
	cl, err := c.getClient(ctx)
	if err != nil {
		return err
	}
	name := BootstrapIdentityName(machineName)
	var errs []error
	for _, obj := range []client.Object{
		&corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Namespace: cpv1alpha1.ControlPlaneNamespace, Name: name}},
		&rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Namespace: cpv1alpha1.ControlPlaneNamespace, Name: name}},
	} {
		if err := cl.Delete(ctx, obj); err != nil && !apierrors.IsNotFound(err) {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("delete bootstrap identity %q: %v", name, errs)
	}
	return nil
}

func BootstrapIdentityName(machineName string) string {
	name := "acp-cp-fetch-" + machineName
	if len(name) <= 63 {
		return name
	}
	sum := sha256.Sum256([]byte(machineName))
	prefixLen := 63 - len("acp-cp-fetch-") - 1 - 8
	return "acp-cp-fetch-" + machineName[:prefixLen] + "-" + hex.EncodeToString(sum[:])[:8]
}
