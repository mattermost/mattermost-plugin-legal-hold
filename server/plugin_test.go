package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	mattermostModel "github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin/plugintest"
	"github.com/mattermost/mattermost/server/public/pluginapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/mattermost/mattermost-plugin-legal-hold/server/config"
)

func TestPlugin_getConfiguration(t *testing.T) {
	p := &Plugin{}
	api := &plugintest.API{}
	p.SetAPI(api)

	c := p.getConfiguration()
	assert.NotNil(t, c)
}

func TestFixedFileSettingsToFileBackendSettings_LocalDriver(t *testing.T) {
	fileSettings := mattermostModel.FileSettings{
		DriverName: new(mattermostModel.ImageDriverLocal),
		Directory:  new("/data/files"),
	}

	result := FixedFileSettingsToFileBackendSettings(fileSettings)

	assert.Equal(t, mattermostModel.ImageDriverLocal, result.DriverName)
	assert.Equal(t, "/data/files", result.Directory)
	// S3 fields should be empty/default for local driver
	assert.Empty(t, result.AmazonS3Bucket)
}

func TestFixedFileSettingsToFileBackendSettings_S3WithAllFieldsSet(t *testing.T) {
	fileSettings := mattermostModel.FileSettings{
		DriverName:                         new(mattermostModel.ImageDriverS3),
		AmazonS3AccessKeyId:                new("access-key"),
		AmazonS3SecretAccessKey:            new("secret-key"),
		AmazonS3Bucket:                     new("my-bucket"),
		AmazonS3PathPrefix:                 new("legal-hold"),
		AmazonS3Region:                     new("us-east-1"),
		AmazonS3Endpoint:                   new("s3.amazonaws.com"),
		AmazonS3SSL:                        new(true),
		AmazonS3SignV2:                     new(false),
		AmazonS3SSE:                        new(true),
		AmazonS3Trace:                      new(false),
		AmazonS3RequestTimeoutMilliseconds: new(int64(30000)),
		AmazonS3UploadPartSizeBytes:        new(int64(10485760)),
		AmazonS3StorageClass:               new("STANDARD_IA"),
	}

	result := FixedFileSettingsToFileBackendSettings(fileSettings)

	assert.Equal(t, mattermostModel.ImageDriverS3, result.DriverName)
	assert.Equal(t, "access-key", result.AmazonS3AccessKeyId)
	assert.Equal(t, "secret-key", result.AmazonS3SecretAccessKey)
	assert.Equal(t, "my-bucket", result.AmazonS3Bucket)
	assert.Equal(t, "legal-hold", result.AmazonS3PathPrefix)
	assert.Equal(t, "us-east-1", result.AmazonS3Region)
	assert.Equal(t, "s3.amazonaws.com", result.AmazonS3Endpoint)
	assert.True(t, result.AmazonS3SSL)
	assert.False(t, result.AmazonS3SignV2)
	assert.True(t, result.AmazonS3SSE)
	assert.False(t, result.AmazonS3Trace)
	assert.Equal(t, int64(30000), result.AmazonS3RequestTimeoutMilliseconds)
	assert.Equal(t, int64(10485760), result.AmazonS3UploadPartSizeBytes)
	assert.Equal(t, "STANDARD_IA", result.AmazonS3StorageClass)
	assert.False(t, result.SkipVerify)
}

func TestFixedFileSettingsToFileBackendSettings_S3WithNilBooleanFields(t *testing.T) {
	// This test verifies the nil-safe handling of boolean pointer fields.
	// When nil, they should default to safe values:
	// - AmazonS3SSL: true (secure by default)
	// - AmazonS3SignV2: false
	// - AmazonS3SSE: false
	// - AmazonS3Trace: false

	fileSettings := mattermostModel.FileSettings{
		DriverName:                         new(mattermostModel.ImageDriverS3),
		AmazonS3AccessKeyId:                new("access-key"),
		AmazonS3SecretAccessKey:            new("secret-key"),
		AmazonS3Bucket:                     new("my-bucket"),
		AmazonS3PathPrefix:                 new(""),
		AmazonS3Region:                     new("us-east-1"),
		AmazonS3Endpoint:                   new(""),
		AmazonS3SSL:                        nil, // Should default to true
		AmazonS3SignV2:                     nil, // Should default to false
		AmazonS3SSE:                        nil, // Should default to false
		AmazonS3Trace:                      nil, // Should default to false
		AmazonS3RequestTimeoutMilliseconds: new(int64(30000)),
	}

	result := FixedFileSettingsToFileBackendSettings(fileSettings)

	require.Equal(t, mattermostModel.ImageDriverS3, result.DriverName)
	assert.True(t, result.AmazonS3SSL, "AmazonS3SSL should default to true when nil")
	assert.False(t, result.AmazonS3SignV2, "AmazonS3SignV2 should default to false when nil")
	assert.False(t, result.AmazonS3SSE, "AmazonS3SSE should default to false when nil")
	assert.False(t, result.AmazonS3Trace, "AmazonS3Trace should default to false when nil")
}

func TestFixedFileSettingsToFileBackendSettings_S3WithNonDefaultBooleanValues(t *testing.T) {
	// This test verifies that when boolean fields are explicitly set to non-default values,
	// they are respected.

	fileSettings := mattermostModel.FileSettings{
		DriverName:                         new(mattermostModel.ImageDriverS3),
		AmazonS3AccessKeyId:                new("access-key"),
		AmazonS3SecretAccessKey:            new("secret-key"),
		AmazonS3Bucket:                     new("my-bucket"),
		AmazonS3PathPrefix:                 new(""),
		AmazonS3Region:                     new("us-east-1"),
		AmazonS3Endpoint:                   new(""),
		AmazonS3SSL:                        new(false), // Explicitly set to non-default
		AmazonS3SignV2:                     new(true),  // Explicitly set to non-default
		AmazonS3SSE:                        new(true),  // Explicitly set to non-default
		AmazonS3Trace:                      new(true),  // Explicitly set to non-default
		AmazonS3RequestTimeoutMilliseconds: new(int64(30000)),
	}

	result := FixedFileSettingsToFileBackendSettings(fileSettings)

	require.Equal(t, mattermostModel.ImageDriverS3, result.DriverName)
	assert.False(t, result.AmazonS3SSL, "AmazonS3SSL should be false when explicitly set")
	assert.True(t, result.AmazonS3SignV2, "AmazonS3SignV2 should be true when explicitly set")
	assert.True(t, result.AmazonS3SSE, "AmazonS3SSE should be true when explicitly set")
	assert.True(t, result.AmazonS3Trace, "AmazonS3Trace should be true when explicitly set")
}

func TestFixedFileSettingsToFileBackendSettings_NilPointerSafety(t *testing.T) {
	// This test verifies that the function doesn't panic when pointer fields are nil.
	// The original bug was direct dereferencing without checking for nil, causing:
	// "panic: runtime error: invalid memory address or nil pointer dereference"
	// SetDefaults(true) inside the function should initialize all nil fields safely.

	t.Run("S3WithNilStringFields", func(t *testing.T) {
		fileSettings := mattermostModel.FileSettings{
			DriverName:          new(mattermostModel.ImageDriverS3),
			AmazonS3AccessKeyId: new("access-key"),
			// All other string fields intentionally left as nil
			AmazonS3SecretAccessKey:            nil,
			AmazonS3Bucket:                     nil,
			AmazonS3PathPrefix:                 nil,
			AmazonS3Region:                     nil,
			AmazonS3Endpoint:                   nil,
			AmazonS3RequestTimeoutMilliseconds: nil,
		}

		// This should not panic
		require.NotPanics(t, func() {
			result := FixedFileSettingsToFileBackendSettings(fileSettings)

			// Verify the function completed successfully and returned sensible values
			assert.Equal(t, mattermostModel.ImageDriverS3, result.DriverName)
			assert.Equal(t, "access-key", result.AmazonS3AccessKeyId)
			// SetDefaults should have populated these with defaults
			assert.NotNil(t, result.AmazonS3Bucket)
			assert.NotNil(t, result.AmazonS3Region)
			assert.True(t, result.AmazonS3SSL, "AmazonS3SSL should default to true")
		})
	})

	t.Run("CompletelyEmptyFileSettings", func(t *testing.T) {
		// All fields are nil - this is the worst-case scenario
		fileSettings := mattermostModel.FileSettings{}

		// This should not panic - SetDefaults should initialize everything
		require.NotPanics(t, func() {
			result := FixedFileSettingsToFileBackendSettings(fileSettings)
			// After SetDefaults, DriverName should be initialized
			assert.NotEmpty(t, result.DriverName)
		})
	})

	t.Run("LocalDriverWithNilDirectory", func(t *testing.T) {
		fileSettings := mattermostModel.FileSettings{
			DriverName: new(mattermostModel.ImageDriverLocal),
			Directory:  nil, // Intentionally nil
		}

		// Should not panic
		require.NotPanics(t, func() {
			result := FixedFileSettingsToFileBackendSettings(fileSettings)
			assert.Equal(t, mattermostModel.ImageDriverLocal, result.DriverName)
			// SetDefaults should have initialized Directory with a default value
			assert.NotEmpty(t, result.Directory)
		})
	})

	t.Run("S3WithNilDriverName", func(t *testing.T) {
		fileSettings := mattermostModel.FileSettings{
			DriverName:          nil, // Intentionally nil
			AmazonS3Bucket:      new("my-bucket"),
			AmazonS3AccessKeyId: new("access-key"),
		}

		// Should not panic even with nil DriverName
		require.NotPanics(t, func() {
			result := FixedFileSettingsToFileBackendSettings(fileSettings)
			// SetDefaults should have initialized DriverName with a default value
			assert.NotEmpty(t, result.DriverName)
		})
	})

	t.Run("S3WithNilTimeout", func(t *testing.T) {
		fileSettings := mattermostModel.FileSettings{
			DriverName:                         new(mattermostModel.ImageDriverS3),
			AmazonS3Bucket:                     new("my-bucket"),
			AmazonS3RequestTimeoutMilliseconds: nil, // Intentionally nil
		}

		// Should not panic with nil timeout
		require.NotPanics(t, func() {
			result := FixedFileSettingsToFileBackendSettings(fileSettings)
			assert.Equal(t, mattermostModel.ImageDriverS3, result.DriverName)
			// SetDefaults should have initialized timeout with a default value
			assert.NotZero(t, result.AmazonS3RequestTimeoutMilliseconds)
		})
	})
}

func TestLoadServerConfigJSON(t *testing.T) {
	t.Run("relative MM_CONFIG uses the config directory search", func(t *testing.T) {
		raw, err := loadServerConfigJSON("config.json", func(path string) ([]byte, error) {
			if strings.HasSuffix(filepath.ToSlash(path), "config/config.json") {
				return []byte(`{"FileSettings":{"AzureStorageAccount":"resolved"}}`), nil
			}
			return nil, os.ErrNotExist
		}, func() ([]byte, error) {
			t.Fatal("database reader should not run for a relative file")
			return nil, nil
		})
		require.NoError(t, err)
		require.Contains(t, string(raw), "resolved")
	})

	t.Run("relative MM_CONFIG ignores a config file beyond the server search", func(t *testing.T) {
		// Five levels under a fixture root, not configSearchDepth and not the
		// checkout path. A shallow working directory used to walk up to / and
		// treat the filesystem root as a candidate.
		root := t.TempDir()
		wd := root
		for range 5 {
			wd = filepath.Join(wd, "level")
		}
		require.NoError(t, os.MkdirAll(wd, 0o750))
		t.Chdir(wd)
		stale := filepath.Join(root, "config", "config.json")
		live := filepath.Join(wd, "config.json")

		raw, err := loadServerConfigJSON("config.json", func(path string) ([]byte, error) {
			if path == stale {
				return []byte(`{"FileSettings":{"AzureStorageAccount":"stale"}}`), nil
			}
			if path == live || path == "config.json" {
				return []byte(`{"FileSettings":{"AzureStorageAccount":"live"}}`), nil
			}
			return nil, os.ErrNotExist
		}, func() ([]byte, error) {
			t.Fatal("database reader should not run for a relative file")
			return nil, nil
		})
		require.NoError(t, err)
		require.Contains(t, string(raw), "live")
		require.NotContains(t, string(raw), "stale")
	})

	t.Run("relative MM_CONFIG that cannot be found is an error", func(t *testing.T) {
		_, err := loadServerConfigJSON("config.json", func(string) ([]byte, error) {
			return nil, os.ErrNotExist
		}, func() ([]byte, error) {
			t.Fatal("database reader should not run for a relative file")
			return nil, nil
		})
		require.Error(t, err)
	})

	t.Run("file error is returned", func(t *testing.T) {
		_, err := loadServerConfigJSON("/missing/config.json", func(string) ([]byte, error) {
			return nil, assert.AnError
		}, func() ([]byte, error) {
			t.Fatal("database reader should not run for a file path")
			return nil, nil
		})
		require.Error(t, err)
	})

	t.Run("dsn does not fall through to a file", func(t *testing.T) {
		_, err := loadServerConfigJSON("postgres://db/mattermost", func(string) ([]byte, error) {
			t.Fatal("file reader should not run for a DSN")
			return []byte(`{"FileSettings":{"AzureStorageAccount":"leftover"}}`), nil
		}, func() ([]byte, error) {
			return nil, assert.AnError
		})
		require.Error(t, err)
	})

	t.Run("empty MM_CONFIG prefers config/config.json", func(t *testing.T) {
		raw, err := loadServerConfigJSON("", func(path string) ([]byte, error) {
			if strings.HasSuffix(filepath.ToSlash(path), "config/config.json") {
				return []byte(`{"FileSettings":{"AzureStorageAccount":"fromconfigdir"}}`), nil
			}
			return nil, os.ErrNotExist
		}, func() ([]byte, error) {
			t.Fatal("database reader should not run when MM_CONFIG is empty")
			return nil, nil
		})
		require.NoError(t, err)
		require.Contains(t, string(raw), "fromconfigdir")
	})

	t.Run("empty MM_CONFIG falls through to config.json", func(t *testing.T) {
		raw, err := loadServerConfigJSON("", func(path string) ([]byte, error) {
			slash := filepath.ToSlash(path)
			inConfigDir := strings.HasSuffix(slash, "config/"+defaultServerConfigFile)
			inWorkingDir := slash == defaultServerConfigFile || (strings.HasSuffix(slash, "/"+defaultServerConfigFile) && !inConfigDir)
			if inWorkingDir {
				return []byte(`{"FileSettings":{"AzureStorageAccount":"fromcwd"}}`), nil
			}
			return nil, os.ErrNotExist
		}, func() ([]byte, error) {
			t.Fatal("database reader should not run when MM_CONFIG is empty")
			return nil, nil
		})
		require.NoError(t, err)
		require.Contains(t, string(raw), "fromcwd")
	})

	t.Run("empty MM_CONFIG with no default file is env only", func(t *testing.T) {
		raw, err := loadServerConfigJSON("", func(string) ([]byte, error) {
			return nil, os.ErrNotExist
		}, func() ([]byte, error) {
			t.Fatal("database reader should not run when the default file is missing")
			return nil, nil
		})
		require.NoError(t, err)
		require.Empty(t, raw)
	})

	t.Run("empty MM_CONFIG returns a real file error", func(t *testing.T) {
		_, err := loadServerConfigJSON("", func(string) ([]byte, error) {
			return nil, os.ErrPermission
		}, func() ([]byte, error) {
			t.Fatal("database reader should not run when the default file cannot be read")
			return nil, nil
		})
		require.Error(t, err)
	})
}

func TestOpenFileBackendEmptyAzureUsesServerStore(t *testing.T) {
	dir := t.TempDir()
	p := &Plugin{}
	api := &plugintest.API{}
	p.SetAPI(api)
	p.SetDriver(&plugintest.Driver{})
	p.Client = pluginapi.NewClient(p.API, p.Driver)
	api.On("LogInfo", mock.Anything, mock.Anything, mock.Anything).Maybe()
	api.On("LogDebug", mock.Anything, mock.Anything, mock.Anything).Maybe()
	api.On("GetUnsanitizedConfig").Return(&mattermostModel.Config{
		FileSettings: mattermostModel.FileSettings{
			DriverName: mattermostModel.NewPointer(mattermostModel.ImageDriverLocal),
			Directory:  mattermostModel.NewPointer(dir),
		},
	})
	p.setConfiguration(&config.Configuration{
		AmazonS3BucketSettings: config.AmazonS3BucketSettings{
			DriverName: config.FilestoreDriverAzure,
			Azure:      config.AzureBlobSettings{AuthMode: "shared_key"},
		},
	})

	backend, err := p.openFileBackend(p.getConfiguration())
	require.NoError(t, err)
	require.Equal(t, mattermostModel.ImageDriverLocal, backend.DriverName())

	_, err = backend.WriteFile(strings.NewReader("hold"), "holds/index.json")
	require.NoError(t, err)
	written, err := os.ReadFile(filepath.Join(dir, "holds", "index.json")) //nolint:gosec // path is under t.TempDir()
	require.NoError(t, err)
	require.Equal(t, "hold", string(written))
}

func TestOpenFileBackendS3IgnoresANestedLocalDriver(t *testing.T) {
	dir := t.TempDir()
	p := &Plugin{}
	api := &plugintest.API{}
	p.SetAPI(api)
	p.SetDriver(&plugintest.Driver{})
	p.Client = pluginapi.NewClient(p.API, p.Driver)
	api.On("LogDebug", mock.Anything, mock.Anything).Maybe()
	p.setConfiguration(&config.Configuration{
		AmazonS3BucketSettings: config.AmazonS3BucketSettings{
			DriverName: config.FilestoreDriverS3,
			Settings: mattermostModel.FileSettings{
				DriverName: mattermostModel.NewPointer(mattermostModel.ImageDriverLocal),
				Directory:  mattermostModel.NewPointer(dir),
			},
		},
	})

	backend, err := p.openFileBackend(p.getConfiguration())
	require.NoError(t, err)
	require.Equal(t, mattermostModel.ImageDriverS3, backend.DriverName())
	entries, readErr := os.ReadDir(dir)
	require.NoError(t, readErr)
	require.Empty(t, entries)
}

func TestOpenFileBackendAzureAccountStaysDedicated(t *testing.T) {
	p := &Plugin{}
	api := &plugintest.API{}
	p.SetAPI(api)
	p.SetDriver(&plugintest.Driver{})
	p.Client = pluginapi.NewClient(p.API, p.Driver)
	api.On("LogDebug", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Maybe()
	api.On("GetUnsanitizedConfig").Return(&mattermostModel.Config{
		ServiceSettings: mattermostModel.ServiceSettings{
			AllowedUntrustedInternalConnections: mattermostModel.NewPointer("10.42.0.0/16"),
		},
	})
	p.setConfiguration(&config.Configuration{
		AmazonS3BucketSettings: config.AmazonS3BucketSettings{
			DriverName: config.FilestoreDriverAzure,
			Azure: config.AzureBlobSettings{
				StorageAccount: "holdfiles",
				AuthMode:       "shared_key",
			},
		},
	})

	_, err := p.openFileBackend(p.getConfiguration())
	require.Error(t, err)
	require.Contains(t, err.Error(), "missing azure container setting")
}

func TestUsesServerFileStore(t *testing.T) {
	blankAzure := &config.Configuration{AmazonS3BucketSettings: config.AmazonS3BucketSettings{
		DriverName: config.FilestoreDriverAzure,
		Azure:      config.AzureBlobSettings{StorageAccount: "  "},
	}}
	require.True(t, usesServerFileStore(blankAzure))

	dedicated := &config.Configuration{AmazonS3BucketSettings: config.AmazonS3BucketSettings{
		DriverName: config.FilestoreDriverAzure,
		Azure:      config.AzureBlobSettings{StorageAccount: "holdfiles"},
	}}
	require.False(t, usesServerFileStore(dedicated))

	server := &config.Configuration{AmazonS3BucketSettings: config.AmazonS3BucketSettings{
		DriverName: config.FilestoreDriverServer,
	}}
	require.True(t, usesServerFileStore(server))

	s3 := &config.Configuration{AmazonS3BucketSettings: config.AmazonS3BucketSettings{
		DriverName: config.FilestoreDriverS3,
	}}
	require.False(t, usesServerFileStore(s3))
}

func TestConfigDSN(t *testing.T) {
	driver, dataSource, table, err := configDSN("postgres://user:pass@db:5432/config?sslmode=disable")
	require.NoError(t, err)
	require.Equal(t, "postgres", driver)
	require.Equal(t, "postgres://user:pass@db:5432/config?sslmode=disable", dataSource)
	require.Equal(t, "configurations", table)

	driver, dataSource, table, err = configDSN("mysql://user:pass@tcp(db:3306)/config")
	require.NoError(t, err)
	require.Equal(t, "mysql", driver)
	require.Equal(t, "user:pass@tcp(db:3306)/config", dataSource)
	require.Equal(t, "Configurations", table)
}
