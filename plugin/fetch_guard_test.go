package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"syscall"
	"testing"

	"github.com/hashicorp/go-hclog"
	"google.golang.org/protobuf/types/known/structpb"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	publicmanifest "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"
)

func TestPublicIP(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "2606:4700:4700::1111": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.20": false,
		"169.254.169.254": false, "100.100.100.100": false, "0.0.0.0": false, "224.0.0.1": false,
		"255.255.255.255": false, "::1": false, "::": false, "fe80::1": false, "fd00::1": false,
		"ff02::1": false, "::ffff:127.0.0.1": false, "::ffff:10.0.0.1": false,
	} {
		if got := publicIP(netip.MustParseAddr(addr)); got != want {
			t.Errorf("publicIP(%s) = %v, want %v", addr, got, want)
		}
	}
}

// withPrivateImages sets the setting for one test.
func withPrivateImages(t *testing.T, on bool) {
	t.Helper()
	old := allowPrivateImages.Load()
	setAllowPrivateImages(on)
	t.Cleanup(func() { setAllowPrivateImages(old) })
}

func pngServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfake"))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchRefusesPrivateAddresses(t *testing.T) {
	srv := pngServer(t) // on 127.0.0.1
	ctx := context.Background()

	withPrivateImages(t, false)
	_, err := fetchURL(ctx, srv.URL+"/4k.png", maxImageBytes)
	if !errors.Is(err, errPrivateAddress) || !strings.HasPrefix(err.Error(), "127.0.0.1: ") {
		t.Fatalf("loopback image: %v", err)
	}

	// The setting lets a pack hosted on the home network through.
	setAllowPrivateImages(true)
	if data, err := fetchURL(ctx, srv.URL+"/4k.png", maxImageBytes); err != nil || !strings.HasPrefix(string(data), "\x89PNG") {
		t.Fatalf("allowed: %q %v", data, err)
	}
	setAllowPrivateImages(false)
	if _, err := fetchURL(ctx, srv.URL+"/4k.png", maxImageBytes); !errors.Is(err, errPrivateAddress) {
		t.Fatalf("after turning it off again: %v", err)
	}
}

// A permitted server that redirects to a private address is refused at the
// redirect: the check runs on every connection, not on the first URL.
func TestFetchRefusesRedirectToPrivateAddress(t *testing.T) {
	private := pngServer(t)
	public := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, private.URL+"/secret.png", http.StatusFound)
	}))
	defer public.Close()
	withPrivateImages(t, false)

	// Stand-in for a public host: only public's own address skips the check.
	publicAddr := strings.TrimPrefix(public.URL, "http://")
	old := fetchClient
	fetchClient = newFetchClient(func(network, address string, c syscall.RawConn) error {
		if address == publicAddr {
			return nil
		}
		return fetchDialControl(network, address, c)
	})
	t.Cleanup(func() { fetchClient.CloseIdleConnections(); fetchClient = old })

	_, err := fetchURL(context.Background(), public.URL+"/badge.png", maxImageBytes)
	if !errors.Is(err, errPrivateAddress) {
		t.Fatalf("redirect to a private address: %v", err)
	}
}

func TestAllowPrivateImagesSetting(t *testing.T) {
	m, err := publicmanifest.Load(manifestJSON)
	if err != nil {
		t.Fatal(err)
	}
	var field *pluginv1.AdminFormField
	for _, f := range m.GetGlobalConfigSchema()[0].GetAdminForm().GetFields() {
		if f.GetKey() == "allow_private_images" {
			field = f
		}
	}
	if field == nil || field.GetControl() != pluginv1.AdminFormControl_ADMIN_FORM_CONTROL_SWITCH || field.GetDefaultValue().GetBoolValue() {
		t.Fatalf("setting: %v", field)
	}

	withPrivateImages(t, false)
	rt := newRuntime(m, &memStore{m: map[string][]byte{}}, hclog.NewNullLogger())
	set := func(on bool) {
		t.Helper()
		setup, _ := structpb.NewStruct(map[string]any{"badgarr_key": "", "silo_api_key": "", "server_url": "", "allow_private_images": on})
		if _, err := rt.Configure(context.Background(), &pluginv1.ConfigureRequest{Config: []*pluginv1.ConfigEntry{{Key: "setup", Value: setup}}}); err != nil {
			t.Fatal(err)
		}
	}
	set(true)
	if !allowPrivateImages.Load() || !rt.settings().AllowPrivateImages {
		t.Fatal("the setting was not applied")
	}
	set(false)
	if allowPrivateImages.Load() {
		t.Fatal("the setting stayed on")
	}
}
