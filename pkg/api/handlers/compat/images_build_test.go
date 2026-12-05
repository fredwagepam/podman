//go:build !remote && (linux || freebsd)

package compat

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.podman.io/podman/v6/version"
)

// secretSrc returns the value of src= in a processed secret option.
func secretSrc(t *testing.T, secret string) string {
	t.Helper()
	for token := range strings.SplitSeq(secret, ",") {
		if val, ok := strings.CutPrefix(token, "src="); ok {
			return val
		}
	}
	t.Fatalf("secret %q has no src=", secret)
	return ""
}

func processTestSecret(t *testing.T, contextDir, secretsDir, name string) string {
	t.Helper()
	secretsJSON := `["id=tok,src=` + name + `"]`
	secrets, err := processSecrets(&BuildQuery{Secrets: secretsJSON}, contextDir, secretsDir, url.Values{"secrets": {secretsJSON}})
	require.NoError(t, err)
	require.Len(t, secrets, 1)
	return secretSrc(t, secrets[0])
}

// Secrets sent inside the context tar are moved out of the context into the scratch
// directory; nothing is left in the context or its parent (#29687).
func TestProcessSecretsFromContextTar(t *testing.T) {
	parent := t.TempDir()
	contextDir := filepath.Join(parent, "ctx")
	secretsDir := filepath.Join(t.TempDir(), "secrets")
	require.NoError(t, os.Mkdir(contextDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(contextDir, "podman-build-secret-0"), []byte("s3cr3t"), 0o600))

	src := processTestSecret(t, contextDir, secretsDir, "podman-build-secret-0")

	require.Equal(t, filepath.Join(secretsDir, "podman-build-secret-0"), src)
	got, err := os.ReadFile(src)
	require.NoError(t, err)
	require.Equal(t, "s3cr3t", string(got))
	require.NoFileExists(t, filepath.Join(contextDir, "podman-build-secret-0"))
	entries, err := os.ReadDir(parent)
	require.NoError(t, err)
	require.Len(t, entries, 1, "parent of the context must only contain the context")
}

// Secrets sent as a separate tar (local API) are already in the scratch directory.
func TestProcessSecretsAlreadyStaged(t *testing.T) {
	contextDir := t.TempDir()
	secretsDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(secretsDir, "podman-build-secret-0"), []byte("s3cr3t"), 0o600))

	src := processTestSecret(t, contextDir, secretsDir, "podman-build-secret-0")

	require.Equal(t, filepath.Join(secretsDir, "podman-build-secret-0"), src)
	entries, err := os.ReadDir(contextDir)
	require.NoError(t, err)
	require.Empty(t, entries)
}

// A secret name must not escape the context directory.
func TestProcessSecretsConfined(t *testing.T) {
	root := t.TempDir()
	contextDir := filepath.Join(root, "ctx")
	require.NoError(t, os.Mkdir(contextDir, 0o755))
	outside := filepath.Join(root, "outside")
	require.NoError(t, os.WriteFile(outside, []byte("x"), 0o600))

	secretsJSON := `["id=tok,src=../outside"]`
	_, err := processSecrets(&BuildQuery{Secrets: secretsJSON}, contextDir, filepath.Join(t.TempDir(), "secrets"), url.Values{"secrets": {secretsJSON}})
	require.Error(t, err)
	require.FileExists(t, outside)
}

func TestCreateBuildOptionsUsesServerTmpDir(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("TMPDIR", tmpDir)

	apiVersion := version.APIVersion[version.Libpod][version.CurrentAPI].FinalizeVersion()
	for _, path := range []string{"/build", "/v" + apiVersion + "/libpod/build"} {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, path, nil)
			options, cleanup, err := createBuildOptions(&BuildQuery{}, &BuildContext{}, nil, request)
			if cleanup != nil {
				t.Cleanup(cleanup)
			}
			require.NoError(t, err)
			require.Equal(t, tmpDir, options.SystemContext.BigFilesTemporaryDir)
		})
	}
}
