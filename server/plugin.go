package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"github.com/gorilla/mux"
	mattermostModel "github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	pluginapi "github.com/mattermost/mattermost/server/public/pluginapi"
	"github.com/mattermost/mattermost/server/v8/platform/shared/filestore"
	"github.com/pkg/errors"

	"github.com/mattermost/mattermost-plugin-legal-hold/server/azureblob"
	"github.com/mattermost/mattermost-plugin-legal-hold/server/config"
	"github.com/mattermost/mattermost-plugin-legal-hold/server/jobs"
	"github.com/mattermost/mattermost-plugin-legal-hold/server/store/kvstore"
	"github.com/mattermost/mattermost-plugin-legal-hold/server/store/sqlstore"
)

const (
	LegalHoldJobID              = "legal_hold_job"
	MattermostEntrySkuShortName = "entry"
)

// Plugin implements the interface expected by the Mattermost server to communicate between the server and plugin processes.
type Plugin struct {
	plugin.MattermostPlugin

	// configurationLock synchronizes access to the configuration.
	configurationLock sync.RWMutex

	// configuration is the active plugin configuration. Consult getConfiguration and
	// setConfiguration for usage.
	configuration *config.Configuration

	// Client is the client interface for the Mattermost plugin API
	Client *pluginapi.Client

	// SQLStore allows direct access to the Mattermost store bypassing the plugin API
	SQLStore *sqlstore.SQLStore

	// KVStore provides tailored access to this plugin's KV Store.
	KVStore kvstore.KVStore

	// FileBackend is where legal hold data is written.
	FileBackend filestore.FileBackend

	// SourceFileBackend is the Mattermost file store. Attachments are read from
	// here. It equals FileBackend when the hold uses the server store.
	SourceFileBackend filestore.FileBackend

	// jobManager allows managing of scheduled tasks
	jobManager *jobs.JobManager

	// legalHoldJob runs the legal hold jobs
	legalHoldJob jobs.LegalHoldJobInterface

	// router holds the HTTP router for the plugin's rest API
	router *mux.Router
}

func (p *Plugin) OnActivate() error {
	// Check for an enterprise license or a development environment
	config := p.API.GetConfig()
	license := p.API.GetLicense()

	if !pluginapi.IsEnterpriseLicensedOrDevelopment(config, license) || (!pluginapi.IsConfiguredForDevelopment(config) && license.SkuShortName == MattermostEntrySkuShortName) {
		return fmt.Errorf("this plugin requires an Enterprise license")
	}

	// Create plugin API client
	p.Client = pluginapi.NewClient(p.API, p.Driver)
	p.Client.Log.Debug("MM LH Plugin: OnActivate called")

	err := p.Client.KV.Delete("cron_legal_hold_job")
	if err != nil {
		return err
	}

	// Setup direct store access
	SQLStore, err := sqlstore.New(p.Client.Store, &p.Client.Log)
	if err != nil {
		p.Client.Log.Error("cannot create SQLStore", "err", err)
		return err
	}
	p.SQLStore = SQLStore
	// FIXME: do we need to handle MM configuration changes?

	p.KVStore = kvstore.NewKVStore(p.Client)

	// Create job manager
	p.jobManager = jobs.NewJobManager(&p.Client.Log)

	return p.Reconfigure()
}

// getConfiguration retrieves the active Configuration under lock, making it safe to use
// concurrently. The active Configuration may change underneath the client of this method, but
// the struct returned by this API call is considered immutable.
func (p *Plugin) getConfiguration() *config.Configuration {
	p.configurationLock.RLock()
	defer p.configurationLock.RUnlock()

	if p.configuration == nil {
		return &config.Configuration{}
	}

	return p.configuration
}

// setConfiguration replaces the active Configuration under lock.
//
// Do not call setConfiguration while holding the configurationLock, as sync.Mutex is not
// reentrant. In particular, avoid using the plugin API entirely, as this may in turn trigger a
// hook back into the plugin. If that hook attempts to acquire this lock, a deadlock may occur.
//
// This method panics if setConfiguration is called with the existing Configuration. This almost
// certainly means that the Configuration was modified without being cloned and may result in
// an unsafe access.
func (p *Plugin) setConfiguration(configuration *config.Configuration) {
	p.configurationLock.Lock()
	defer p.configurationLock.Unlock()

	if configuration != nil && p.configuration == configuration {
		// Ignore assignment if the Configuration struct is empty. Go will optimize the
		// allocation for same to point at the same memory address, breaking the check
		// above.
		if reflect.ValueOf(*configuration).NumField() == 0 {
			return
		}

		panic("setConfiguration called with the existing Configuration")
	}

	p.configuration = configuration
}

// OnConfigurationChange is invoked when Configuration changes may have been made.
func (p *Plugin) OnConfigurationChange() error {
	configuration := new(config.Configuration)

	// Load the public Configuration fields from the Mattermost server Configuration.
	if err := p.API.LoadPluginConfiguration(configuration); err != nil {
		return errors.Wrap(err, "failed to load plugin Configuration")
	}

	p.setConfiguration(configuration)

	return p.Reconfigure()
}

func (p *Plugin) Reconfigure() error {
	// Don't do anything if the plugin isn't activated yet.
	if p.Client == nil {
		return nil
	}

	p.Client.Log.Debug("Plugin.Reconfigure() called")

	if p.Client.Configuration.GetConfig() == nil {
		p.Client.Log.Info("Client GetConfig() is nil")
		return nil
	}

	// Reinitialise the filestore backend. A dedicated S3 bucket, Azure Blob
	// container, or local directory is used when selected. Otherwise the
	// server file store is used, including a blobfuse mount and the server's
	// own azureblob driver. An Azure Blob selection with no storage account
	// means that existing store: the plugin form was saved before an account
	// was entered, and failing activation there takes the whole plugin down.
	// A failure of a store that was actually configured leaves the saved
	// selection unchanged. Switching stores on a transient error would send
	// later reads and writes to a different place than the archives already written.
	// One snapshot for the open and for the decision to also open the source
	// store. A save between those two reads could test a different store than
	// the one that was opened.
	conf := p.getConfiguration()
	filesBackend, err := p.openFileBackend(conf)
	if err != nil {
		p.Client.Log.Error("unable to initialize the files storage", "err", err)
		return errors.Wrap(err, "unable to initialize the files storage")
	}

	sourceBackend := filesBackend
	// An empty Azure account already opened the Mattermost store above. A
	// second client for that same store would fail the pointer comparison in
	// copyAttachment and stream every attachment instead of copying in place.
	if !usesServerFileStore(conf) {
		fileSettings, settingsErr := p.serverFileSettings()
		if settingsErr != nil {
			return settingsErr
		}
		sourceBackend, err = p.newFileBackend(fileSettings)
		if err != nil {
			p.Client.Log.Error("unable to initialize the Mattermost file store", "err", err)
			return errors.Wrap(err, "unable to initialize the Mattermost file store")
		}
	}

	// Perform a filesystem check if enabled
	if conf.EnableFilestoreConnectionTest {
		p.Client.Log.Debug("Performing filestore connection test")
		if err = filesBackend.TestConnection(); err != nil {
			err = errors.Wrap(err, "connection test for filestore failed")
			p.Client.Log.Error(err.Error())
			// Returning here would stop the plugin from activating, and the
			// admin could not reach the settings form to correct a wrong
			// bucket, container or key. A dedicated store therefore falls back
			// to the Mattermost file store for this run. The saved selection
			// is not changed, so the next configuration save or restart tests
			// the dedicated store again. The server store has no other store
			// to fall back to, so its failure is still returned.
			if usesServerFileStore(conf) {
				return err
			}
			p.Client.Log.Warn("Using the Mattermost file store because the dedicated filestore is not reachable")
			filesBackend = sourceBackend
			if err = filesBackend.TestConnection(); err != nil {
				err = errors.Wrap(err, "connection test for the Mattermost file store failed")
				p.Client.Log.Error(err.Error())
				return err
			}
		}
		if sourceBackend != filesBackend {
			if err = sourceBackend.TestConnection(); err != nil {
				err = errors.Wrap(err, "connection test for the Mattermost file store failed")
				p.Client.Log.Error(err.Error())
				return err
			}
		}
	} else {
		p.Client.Log.Debug("Skipping filestore connection test")
	}

	p.FileBackend = filesBackend
	p.SourceFileBackend = sourceBackend

	// Check all legal holds on plugin activation to prevent corrupt states:
	// - For legal holds that supposedly don't have messages, check if the index exist
	//   and update the field accordingly.
	//
	// Ignore errors during plugin activation to ensure working operation and
	// allowing debugging in parallel since most errors on this block would come
	// from KVStorage problems and that would require manual intervention in the
	// database.
	legalHolds, err := p.KVStore.GetAllLegalHolds()
	if err != nil {
		p.Client.Log.Error("Failed to get legal holds during activation", "err", err)
		return err
	}

	for _, lh := range legalHolds {
		oldLH := lh.DeepCopy()

		// Check the filebackend if the legal hold doesn't have messages, continue otherwise.
		if !lh.HasMessages {
			// Update the field value
			lh.HasMessages, err = p.FileBackend.FileExists(lh.IndexPath())
			if err != nil {
				p.Client.Log.Error("Failed to check if legal hold index exists during activation", "legal_hold_id", lh.ID, "err", err)
			}
		}

		// Update the legal hold
		if _, err = p.KVStore.UpdateLegalHold(lh, oldLH); err != nil {
			p.Client.Log.Error("Failed to update legal hold during activation", "legal_hold_id", lh.ID, "err", err)
		}
	}

	// Remove old job if exists
	if p.legalHoldJob != nil {
		if err = p.jobManager.RemoveJob(LegalHoldJobID, 0); err != nil {
			return err
		}
		p.Client.Log.Info("Stopped old job")
	}

	// Create new job
	p.legalHoldJob, err = jobs.NewLegalHoldJob(LegalHoldJobID, p.API, p.Client, p.SQLStore, p.KVStore, p.FileBackend, p.SourceFileBackend)
	if err != nil {
		return fmt.Errorf("cannot create legal hold job: %w", err)
	}
	if err := p.jobManager.AddJob(p.legalHoldJob); err != nil {
		return fmt.Errorf("cannot add legal hold job: %w", err)
	}
	_ = p.jobManager.OnConfigurationChange(p.getConfiguration())

	return nil
}

// openFileBackend opens the store selected in the plugin settings, or the
// Mattermost server file store when the selection is "server".
func (p *Plugin) openFileBackend(conf *config.Configuration) (filestore.FileBackend, error) {
	switch conf.AmazonS3BucketSettings.EffectiveDriver() {
	case config.FilestoreDriverS3:
		// The selected driver wins over a leftover Settings.DriverName. A saved
		// S3 choice that still says "local" would otherwise write the hold to disk.
		settings := conf.AmazonS3BucketSettings.Settings
		settings.DriverName = mattermostModel.NewPointer(mattermostModel.ImageDriverS3)
		return filestore.NewFileBackend(FixedFileSettingsToFileBackendSettings(settings))
	case config.FilestoreDriverAzure:
		settings := pluginAzureSettings(conf.AmazonS3BucketSettings.Azure)
		// No account means "use the store Mattermost is already using". On a
		// blobfuse cluster that store is the local driver pointed at the mount.
		// On a native azureblob cluster it is the server's Azure file settings.
		// A saved account still opens that dedicated container, and a missing
		// container or key on that account is still an error.
		if strings.TrimSpace(settings.StorageAccount) == "" {
			fileSettings, err := p.serverFileSettings()
			if err != nil {
				return nil, err
			}
			driver := ""
			if fileSettings.DriverName != nil {
				driver = *fileSettings.DriverName
			}
			p.Client.Log.Info("Legal hold Azure Blob account is empty; using the Mattermost file store", "server_driver", driver)
			return p.newFileBackend(fileSettings)
		}
		p.Client.Log.Debug("Legal hold filestore is a dedicated Azure Blob container", "account", settings.StorageAccount, "container", settings.Container, "auth_mode", settings.AuthMode)
		settings.AllowedUntrustedInternalConnections = p.allowedUntrustedConnections()
		return azureblob.New(settings)
	case config.FilestoreDriverLocal:
		if conf.AmazonS3BucketSettings.Directory == "" {
			return nil, errors.New("local filestore directory is required")
		}
		return filestore.NewFileBackend(filestore.FileBackendSettings{
			DriverName: mattermostModel.ImageDriverLocal,
			Directory:  conf.AmazonS3BucketSettings.Directory,
		})
	default:
		fileSettings, err := p.serverFileSettings()
		if err != nil {
			return nil, err
		}
		return p.newFileBackend(fileSettings)
	}
}

func (p *Plugin) serverFileSettings() (mattermostModel.FileSettings, error) {
	if p.Client.Configuration.GetUnsanitizedConfig() == nil {
		return mattermostModel.FileSettings{}, errors.New("server configuration is not available")
	}
	return p.Client.Configuration.GetUnsanitizedConfig().FileSettings, nil
}

func pluginAzureSettings(in config.AzureBlobSettings) azureblob.Settings {
	settings := azureblob.Settings{
		StorageAccount: in.StorageAccount,
		AuthMode:       in.AuthMode,
		AccessKey:      in.AccessKey,
		Container:      in.Container,
		PathPrefix:     in.PathPrefix,
		Cloud:          in.Cloud,
		Endpoint:       in.Endpoint,
		SSL:            in.SSL,
	}
	if in.RequestTimeoutMilliseconds > 0 {
		timeout := in.RequestTimeoutMilliseconds
		settings.RequestTimeoutMilliseconds = &timeout
	}
	return settings
}

// newFileBackend opens the Mattermost server file store from the config the
// running server already applied. That snapshot includes Azure fields and the
// untrusted-connection policy, so a native azureblob server store uses
// Mattermost's own client rather than a second copy of the settings.
// usesServerFileStore reports whether the hold is written to the store
// Mattermost is already using. Azure with a blank account is that case.
func usesServerFileStore(conf *config.Configuration) bool {
	switch conf.AmazonS3BucketSettings.EffectiveDriver() {
	case config.FilestoreDriverServer:
		return true
	case config.FilestoreDriverAzure:
		return strings.TrimSpace(conf.AmazonS3BucketSettings.Azure.StorageAccount) == ""
	default:
		return false
	}
}

func (p *Plugin) allowedUntrustedConnections() string {
	cfg := p.Client.Configuration.GetUnsanitizedConfig()
	if cfg == nil || cfg.ServiceSettings.AllowedUntrustedInternalConnections == nil {
		return ""
	}
	return *cfg.ServiceSettings.AllowedUntrustedInternalConnections
}

func (p *Plugin) newFileBackend(fileSettings mattermostModel.FileSettings) (filestore.FileBackend, error) {
	fileSettings.SetDefaults(true)
	allowed := p.allowedUntrustedConnections()
	driver := ""
	if fileSettings.DriverName != nil {
		driver = *fileSettings.DriverName
	}
	p.Client.Log.Debug("Legal hold is using the Mattermost file store", "driver", driver)
	return filestore.NewFileBackend(filestore.NewFileBackendSettingsFromConfig(&fileSettings, true, false, allowed))
}

// defaultServerConfigFile is the file name the server uses when --config and
// MM_CONFIG are both unset. The server looks for it under config/ before the
// working directory.
const defaultServerConfigFile = "config.json"

// loadServerConfigJSON reads the server config document from the source
// MM_CONFIG selects. An empty MM_CONFIG uses the same relative search as the
// server. A missing default file is env-only, not an error and not a database
// read. A named file or DSN that fails is returned as-is.
func loadServerConfigJSON(mmConfig string, readFile func(string) ([]byte, error), readDB func() ([]byte, error)) ([]byte, error) {
	if mmConfig == "" {
		return readDefaultServerConfig(readFile)
	}
	if strings.Contains(mmConfig, "://") {
		if readDB == nil {
			return nil, errors.New("MM_CONFIG names a database but no config reader is available")
		}
		return readDB()
	}
	if filepath.IsAbs(mmConfig) {
		raw, err := readFile(mmConfig)
		if err != nil {
			return nil, fmt.Errorf("read MM_CONFIG file: %w", err)
		}
		return raw, nil
	}
	return readNamedServerConfig(mmConfig, readFile)
}

// readDefaultServerConfig follows the server's search for an unset MM_CONFIG:
// config/config.json near the working directory or the executable, then
// config.json itself. The first readable file wins. A path that exists but
// cannot be read is returned; later candidates are not a fallback.
func readDefaultServerConfig(readFile func(string) ([]byte, error)) ([]byte, error) {
	if readFile == nil {
		return nil, nil
	}
	for _, candidate := range configCandidates(defaultServerConfigFile) {
		raw, err := readFile(candidate)
		if err == nil {
			return raw, nil
		}
		if os.IsNotExist(err) {
			continue
		}
		return nil, fmt.Errorf("read default config file %s: %w", candidate, err)
	}
	return nil, nil
}

// readNamedServerConfig resolves a relative MM_CONFIG name the way the server
// does. An explicit name that cannot be found is an error. A file that exists
// but cannot be read is not replaced with a later candidate.
func readNamedServerConfig(name string, readFile func(string) ([]byte, error)) ([]byte, error) {
	if readFile == nil {
		return nil, fmt.Errorf("read MM_CONFIG file %s: %w", name, os.ErrNotExist)
	}
	for _, candidate := range configCandidates(name) {
		raw, err := readFile(candidate)
		if err == nil {
			return raw, nil
		}
		if os.IsNotExist(err) {
			continue
		}
		return nil, fmt.Errorf("read MM_CONFIG file %s: %w", candidate, err)
	}
	return nil, fmt.Errorf("read MM_CONFIG file %s: %w", name, os.ErrNotExist)
}

// configSearchDepth matches v6 fileutils.CommonBaseSearchPaths: the starting
// directory plus four parents. A config/config.json further up the tree is
// outside the server's search, and preferring it would read a different file
// than the server.
const configSearchDepth = 5

// configCandidates matches mattermost-server config.resolveConfigFilePath for a
// relative file name: config/<name> within configSearchDepth of the working
// directory and the executable, then the name in the working directory.
func configCandidates(name string) []string {
	var candidates []string
	seen := map[string]struct{}{}
	add := func(p string) {
		if p == "" {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		candidates = append(candidates, p)
	}
	var roots []string
	if wd, err := os.Getwd(); err == nil {
		roots = append(roots, wd)
	}
	if exe, err := os.Executable(); err == nil {
		roots = append(roots, filepath.Dir(exe))
	}
	for _, root := range roots {
		dir := root
		for range configSearchDepth {
			add(filepath.Join(dir, "config", name))
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	add(name)
	if wd, err := os.Getwd(); err == nil {
		add(filepath.Join(wd, name))
	}
	return candidates
}

// FixedFileSettingsToFileBackendSettings converts FileSettings to FileBackendSettings.
// It calls SetDefaults(true) first, so every nil pointer field is initialized before the
// conversion and the upstream helper cannot dereference a nil pointer.
func FixedFileSettingsToFileBackendSettings(fileSettings mattermostModel.FileSettings) filestore.FileBackendSettings {
	fileSettings.SetDefaults(true)

	return filestore.NewFileBackendSettingsFromConfig(&fileSettings, true, false, "")
}
