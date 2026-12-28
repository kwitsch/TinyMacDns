// Package config reads the settings of the server from environment variables and Docker secrets.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/v2"
)

const (
	// SecretsDir is where Docker mounts the secrets of a service.
	SecretsDir = "/run/secrets"

	prefix = "TMD_"
	// The delimiter of the variable names. Host names may contain dots, so the usual one does not work.
	delimiter = "_"
)

// Config holds all settings.
type Config struct {
	Redis   Redis
	Hosts   []Host
	Verbose bool
}

// Redis configures the connection to the ARP table. The koanf tags name the
// environment variables: redis, address is TMD_REDIS_ADDRESS.
type Redis struct {
	Address  string `koanf:"address"`
	Username string `koanf:"username"`
	Password string `koanf:"password"`
	Database int    `koanf:"database"`
	// Attempts and Cooldown limit how long the start waits for the server.
	Attempts int           `koanf:"attempts"`
	Cooldown time.Duration `koanf:"cooldown"`
	// Interval is the time between two refreshes. The misspelled name is the public one.
	Interval time.Duration `koanf:"intervall"`
}

// Host is a name with the hardware addresses it may have, in the order of preference.
type Host struct {
	Name string
	MACs []net.HardwareAddr
}

// Load reads the configuration from environ, which has the format of os.Environ,
// and from the files in secretsDir. A secret takes precedence over a variable.
func Load(environ []string, secretsDir string) (*Config, error) {
	secrets, err := readSecrets(secretsDir)
	if err != nil {
		return nil, err
	}

	k := koanf.New(delimiter)

	provider := env.Provider(delimiter, env.Opt{
		Prefix:      prefix,
		EnvironFunc: func() []string { return slices.Concat(environ, secrets) },
		TransformFunc: func(key, value string) (string, any) {
			// An empty variable counts as unset, as in a compose file with ${VAR:-}.
			value = strings.TrimSpace(value)
			if value == "" {
				return "", nil
			}

			return strings.ToLower(strings.TrimPrefix(key, prefix)), value
		},
	})
	if err := k.Load(provider, nil); err != nil {
		return nil, fmt.Errorf("read environment: %w", err)
	}

	raw := struct {
		Redis Redis `koanf:"redis"`
		Hosts map[string]struct {
			MAC map[int]string `koanf:"mac"`
		} `koanf:"hosts"`
		Verbose bool `koanf:"verbose"`
	}{
		Redis: Redis{Attempts: 3, Cooldown: time.Second, Interval: 5 * time.Minute},
	}
	if err := k.Unmarshal("", &raw); err != nil {
		return nil, fmt.Errorf("parse %s* settings: %w", prefix, err)
	}

	if raw.Redis.Interval <= 0 {
		return nil, fmt.Errorf("%sREDIS_INTERVALL: %s is not a positive duration", prefix, raw.Redis.Interval)
	}

	c := &Config{Redis: raw.Redis, Verbose: raw.Verbose}

	for _, name := range slices.Sorted(maps.Keys(raw.Hosts)) {
		host, err := newHost(name, raw.Hosts[name].MAC)
		if err != nil {
			return nil, err
		}

		c.Hosts = append(c.Hosts, host)
	}

	return c, nil
}

func newHost(name string, macs map[int]string) (Host, error) {
	if len(macs) == 0 {
		return Host{}, fmt.Errorf("%sHOSTS_%s: expected %sHOSTS_<hostname>_MAC_<n> with a host name without underscore",
			prefix, name, prefix)
	}

	host := Host{Name: name}

	for _, n := range slices.Sorted(maps.Keys(macs)) {
		mac, err := net.ParseMAC(macs[n])
		if err != nil {
			return Host{}, fmt.Errorf("%sHOSTS_%s_MAC_%d: %w", prefix, name, n, err)
		}

		host.MACs = append(host.MACs, mac)
	}

	return host, nil
}

// readSecrets returns the secrets with the prefix of the settings in the format of os.Environ.
func readSecrets(dir string) ([]string, error) {
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf("read secrets: %w", err)
	}

	var secrets []string

	for _, file := range files {
		if file.IsDir() || !strings.HasPrefix(file.Name(), prefix) {
			continue
		}

		value, err := fs.ReadFile(os.DirFS(dir), file.Name())
		if err != nil {
			return nil, fmt.Errorf("read secret from %s: %w", dir, err)
		}

		secrets = append(secrets, file.Name()+"="+string(value))
	}

	return secrets, nil
}
