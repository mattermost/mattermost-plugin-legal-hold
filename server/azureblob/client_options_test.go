package azureblob

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestClientOptionsPublicCloudKeepsTheSDKTransport(t *testing.T) {
	require.Nil(t, clientOptions(Settings{Cloud: CloudCommercial}))
	require.Nil(t, clientOptions(Settings{Cloud: CloudGovernment}))
}

func TestClientOptionsCustomCloudRejectsLoopback(t *testing.T) {
	opts := clientOptions(Settings{Cloud: CloudCustom})
	require.NotNil(t, opts)
	client, ok := opts.Transport.(*http.Client)
	require.True(t, ok)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:9/", nil)
	require.NoError(t, err)
	_, err = client.Do(req)
	require.Error(t, err)
	require.Contains(t, err.Error(), "reserved")
}

func TestClientOptionsCustomCloudAllowsAnAllowlistedHost(t *testing.T) {
	opts := clientOptions(Settings{
		Cloud:                               CloudCustom,
		AllowedUntrustedInternalConnections: "127.0.0.1",
	})
	require.NotNil(t, opts)
	client, ok := opts.Transport.(*http.Client)
	require.True(t, ok)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:9/", nil)
	require.NoError(t, err)
	_, err = client.Do(req)
	require.Error(t, err)
	require.NotContains(t, err.Error(), "reserved")
}
