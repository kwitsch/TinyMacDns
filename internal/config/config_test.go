package config

import (
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func mac(t *testing.T, s string) net.HardwareAddr {
	t.Helper()

	addr, err := net.ParseMAC(s)
	if err != nil {
		t.Fatal(err)
	}

	return addr
}

func noSecrets(t *testing.T) string {
	t.Helper()

	return filepath.Join(t.TempDir(), "missing")
}

func TestDefaults(t *testing.T) {
	t.Parallel()

	got, err := Load([]string{"PATH=/bin", "TMD_REDIS_ATTEMPTS=", "TMD_VERBOSE= "}, noSecrets(t))
	if err != nil {
		t.Fatal(err)
	}

	want := &Config{Redis: Redis{Attempts: 3, Cooldown: time.Second, Interval: 5 * time.Minute}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestAllSettings(t *testing.T) {
	t.Parallel()

	got, err := Load([]string{
		"TMD_VERBOSE=True",
		"TMD_REDIS_ADDRESS=redis:6379",
		"TMD_REDIS_USERNAME=user",
		"TMD_REDIS_PASSWORD=pass=word_1",
		"TMD_REDIS_DATABASE=2",
		"TMD_REDIS_ATTEMPTS=7",
		"TMD_REDIS_COOLDOWN=3s",
		"TMD_REDIS_INTERVALL=1m",
		"TMD_HOSTS_ExamplePC1_MAC_1=1a:2b:3c:4d:2a:4b",
	}, noSecrets(t))
	if err != nil {
		t.Fatal(err)
	}

	want := &Config{
		Verbose: true,
		Redis: Redis{
			Address: "redis:6379", Username: "user", Password: "pass=word_1", Database: 2,
			Attempts: 7, Cooldown: 3 * time.Second, Interval: time.Minute,
		},
		Hosts: []Host{{Name: "examplepc1", MACs: []net.HardwareAddr{mac(t, "1a:2b:3c:4d:2a:4b")}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// The number gives the order of preference; a map would return the addresses in random order.
func TestMACsAreOrderedByNumber(t *testing.T) {
	t.Parallel()

	got, err := Load([]string{
		"TMD_HOSTS_pc_MAC_10=00:00:00:00:00:10",
		"TMD_HOSTS_pc_MAC_2=00:00:00:00:00:02",
		"TMD_HOSTS_pc_MAC_1=00:00:00:00:00:01",
		"TMD_HOSTS_pc_MAC_3=00:00:00:00:00:03",
	}, noSecrets(t))
	if err != nil {
		t.Fatal(err)
	}

	var macs []string
	for _, m := range got.Hosts[0].MACs {
		macs = append(macs, m.String()[15:])
	}

	if order := strings.Join(macs, " "); order != "01 02 03 10" {
		t.Errorf("got order %s", order)
	}
}

func TestHostNameWithDots(t *testing.T) {
	t.Parallel()

	got, err := Load([]string{"TMD_HOSTS_pc.home.lan_MAC_1=1a:2b:3c:4d:2a:4b"}, noSecrets(t))
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Hosts) != 1 || got.Hosts[0].Name != "pc.home.lan" {
		t.Errorf("got %+v", got.Hosts)
	}
}

func TestSecrets(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for name, value := range map[string]string{
		"TMD_REDIS_PASSWORD": "from secret\n",
		"TMD_REDIS_USERNAME": "",
		"OTHER":              "ignored",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Mkdir(filepath.Join(dir, "TMD_DIR"), 0o700); err != nil {
		t.Fatal(err)
	}

	got, err := Load([]string{"TMD_REDIS_PASSWORD=from env", "TMD_REDIS_USERNAME=user"}, dir)
	if err != nil {
		t.Fatal(err)
	}

	if got.Redis.Password != "from secret" || got.Redis.Username != "user" {
		t.Errorf("got %+v", got.Redis)
	}
}

func TestUnreadableSecret(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.Symlink("missing", filepath.Join(dir, "TMD_REDIS_PASSWORD")); err != nil {
		t.Fatal(err)
	}

	if _, err := Load(nil, dir); err == nil || !strings.Contains(err.Error(), "TMD_REDIS_PASSWORD") {
		t.Errorf("got error %v", err)
	}
}

func TestInvalidValues(t *testing.T) {
	t.Parallel()

	for setting, want := range map[string]string{
		"TMD_REDIS_COOLDOWN=5":                    "cooldown",
		"TMD_REDIS_DATABASE=one":                  "database",
		"TMD_REDIS_INTERVALL=0s":                  "TMD_REDIS_INTERVALL",
		"TMD_REDIS_INTERVALL=-5m":                 "TMD_REDIS_INTERVALL",
		"TMD_HOSTS_pc_MAC_1=1a:2b:3c":             "TMD_HOSTS_pc_MAC_1",
		"TMD_HOSTS_pc_MAC_x=1a:2b:3c:4d:2a:4b":    "mac",
		"TMD_HOSTS_my_pc_MAC_1=1a:2b:3c:4d:2a:4b": "without underscore",
		"TMD_HOSTS_pc_MACS_1=1a:2b:3c:4d:2a:4b":   "TMD_HOSTS_pc",
	} {
		t.Run(setting, func(t *testing.T) {
			t.Parallel()

			_, err := Load([]string{setting}, noSecrets(t))
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(want)) {
				t.Errorf("got error %v, want one that names %q", err, want)
			}
		})
	}
}
