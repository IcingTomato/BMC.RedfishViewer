package redfish

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IcingTomato/BMC.RedfishViewer/internal/config"
)

func TestParseLogTimeConvertsToLocal(t *testing.T) {
	utcStr := "2026-06-15T02:30:00Z"
	parsed, ok := ParseLogTime(utcStr)
	if !ok {
		t.Fatalf("expected %s to parse", utcStr)
	}
	want := time.Date(2026, 6, 15, 2, 30, 0, 0, time.UTC).Local()
	if !parsed.Equal(want) || parsed.Location() != time.Local {
		t.Fatalf("got %v (%v), want %v (%v)", parsed, parsed.Location(), want, want.Location())
	}
	// Verify trailing lowercase 'z' works without corrupting non-trailing characters.
	parsed2, ok := ParseLogTime("2026-06-15T02:30:00z")
	if !ok || !parsed2.Equal(want) {
		t.Fatalf("lowercase trailing z failed: %v %v", parsed2, ok)
	}
	// Verify Unix ms works.
	ms := strconv.FormatInt(want.UnixMilli(), 10)
	parsed3, ok := ParseLogTime(ms)
	if !ok || parsed3.UnixMilli() != want.UnixMilli() {
		t.Fatalf("unix ms failed: %v %v", parsed3, ok)
	}
}

func TestLogFilterLocalClockAndRange(t *testing.T) {
	// Construct a UTC timestamp corresponding to 09:30:15 local time.
	localMoment := time.Date(2026, 6, 15, 9, 30, 15, 0, time.Local)
	utcRaw := localMoment.UTC().Format(time.RFC3339)

	// Flexible single-digit hour "9:30" should match!
	f, err := BuildFilter(FilterInput{ExactDate: "2026-06-15", ExactTime: "9:30"}, localMoment)
	if err != nil {
		t.Fatalf("BuildFilter failed: %v", err)
	}
	if !f.Matches(utcRaw) {
		t.Fatalf("expected UTC %s (local %s) to match 2026-06-15 9:30", utcRaw, localMoment)
	}

	// Wrong hour should not match.
	fMiss, _ := BuildFilter(FilterInput{ExactDate: "2026-06-15", ExactTime: "10:30"}, localMoment)
	if fMiss.Matches(utcRaw) {
		t.Fatalf("expected mismatch for 10:30")
	}

	// Relative duration should match recent log.
	fDur, err := BuildFilter(FilterInput{Duration: "2h"}, localMoment.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("duration filter failed: %v", err)
	}
	if !fDur.Matches(utcRaw) {
		t.Fatalf("expected duration 2h to match")
	}
}

func TestClientRefreshBypassesCacheAndSessionAuth(t *testing.T) {
	var rootHits int32
	var sessionDeleted int32
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/SessionService/Sessions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.Header().Set("X-Auth-Token", "tok-123")
			w.Header().Set("Location", "/redfish/v1/SessionService/Sessions/1")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"1"}`))
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	})
	mux.HandleFunc("/redfish/v1/SessionService/Sessions/1", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete && r.Header.Get("X-Auth-Token") == "tok-123" {
			atomic.AddInt32(&sessionDeleted, 1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Auth-Token") != "tok-123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		n := atomic.AddInt32(&rootHits, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"Id":"RootService","Hit":%d}`, n)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	settings := config.ConnectionSettings{
		Scheme:         "http",
		Port:           port,
		TimeoutSeconds: 5,
		Retries:        0,
		Workers:        4,
		UserName:       "admin",
		Password:       "pw",
		AuthMode:       config.AuthAuto,
	}
	client, err := NewClient(u.Hostname(), settings)
	if err != nil {
		t.Fatal(err)
	}
	r1, err := client.Get(context.Background(), "/redfish/v1/", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := client.Get(context.Background(), "/redfish/v1/", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Text != r2.Text {
		t.Fatalf("expected cache hit, got %s vs %s", r1.Text, r2.Text)
	}
	r3, err := client.Get(context.Background(), "/redfish/v1/", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r3.Text == r1.Text {
		t.Fatalf("expected refresh=true to bypass cache, both returned %s", r3.Text)
	}
	client.Close()
	if atomic.LoadInt32(&sessionDeleted) != 1 {
		t.Fatalf("expected Close() to DELETE Redfish session token")
	}
}

func TestCollectionTailFirstAndConcurrentExpand(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/SessionService/Sessions", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound) // trigger Basic fallback
	})
	mux.HandleFunc("/redfish/v1/Logs/Entries", func(w http.ResponseWriter, r *http.Request) {
		// Return 10 oldest-first log refs.
		members := make([]map[string]string, 10)
		for i := 0; i < 10; i++ {
			members[i] = map[string]string{"@odata.id": fmt.Sprintf("/redfish/v1/Logs/Entries/%d", i+1)}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Members": members})
	})
	mux.HandleFunc("/redfish/v1/Logs/Entries/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/redfish/v1/Logs/Entries/")
		n, _ := strconv.Atoi(id)
		ts := time.Date(2026, 6, 15, 10, n, 0, 0, time.UTC).Format(time.RFC3339)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Id":       id,
			"Created":  ts,
			"Severity": "OK",
			"Message":  "Entry " + id,
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	client, err := NewClient(u.Hostname(), config.ConnectionSettings{
		Scheme: "http", Port: port, TimeoutSeconds: 5, Retries: 0, Workers: 4,
		UserName: "admin", Password: "pw", AuthMode: config.AuthAuto,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	members, err := client.GetCollection(context.Background(), "/redfish/v1/Logs/Entries", CollectionOptions{
		Expand:    true,
		Limit:     3,
		TailFirst: true,
		Workers:   4,
	})
	if err != nil {
		t.Fatalf("GetCollection TailFirst failed: %v", err)
	}
	if len(members) != 3 {
		t.Fatalf("expected 3 newest entries, got %d", len(members))
	}
	if GetString(members[0].Data, "Id") != "8" || GetString(members[2].Data, "Id") != "10" {
		t.Fatalf("expected entries 8,9,10, got %v %v %v",
			GetString(members[0].Data, "Id"), GetString(members[1].Data, "Id"), GetString(members[2].Data, "Id"))
	}
}

func TestHGXModeNeverScansOtherServices(t *testing.T) {
	var scanned int32
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/SessionService/Sessions", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&scanned, 1)
		_, _ = w.Write([]byte(`{"Systems":{"@odata.id":"/redfish/v1/Systems"}}`))
	})
	mux.HandleFunc(HgxLogEntriesURL, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"message":"HGX unavailable"}}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	client, err := NewClient(u.Hostname(), config.ConnectionSettings{
		Scheme: "http", Port: port, TimeoutSeconds: 5, Retries: 2, Workers: 2,
		UserName: "admin", Password: "pw", AuthMode: config.AuthBasic,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	svc := NewService(client)
	res, err := svc.CollectLogs(context.Background(), "hgx", LogFilter{}, 50, "", nil)
	if err != nil {
		t.Fatalf("CollectLogs hgx should return error inside result.Errors, got %v", err)
	}
	if atomic.LoadInt32(&scanned) != 0 {
		t.Fatalf("HGX mode must not scan /redfish/v1/ or other services")
	}
	if len(res.Errors) == 0 {
		t.Fatalf("expected HTTP 503 error to be surfaced explicitly")
	}
}

func TestCustomCAWithIntermediateChain(t *testing.T) {
	// Generate Root CA -> Intermediate CA -> Server leaf cert.
	rootKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test Root CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	rootDER, _ := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	rootCert, _ := x509.ParseCertificate(rootDER)

	interKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	interTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "Test Intermediate CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	interDER, _ := x509.CreateCertificate(rand.Reader, interTmpl, rootCert, &interKey.PublicKey, rootKey)
	interCert, _ := x509.ParseCertificate(interDER)

	leafKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(3),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	leafDER, _ := x509.CreateCertificate(rand.Reader, leafTmpl, interCert, &leafKey.PublicKey, interKey)

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Id":"Root"}`))
	}))
	srv.TLS = &tls.Config{
		Certificates: []tls.Certificate{{
			Certificate: [][]byte{leafDER, interDER},
			PrivateKey:  leafKey,
		}},
	}
	srv.StartTLS()
	defer srv.Close()

	caPath := filepath.Join(t.TempDir(), "root.pem")
	rootPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER})
	if err := os.WriteFile(caPath, rootPEM, 0o600); err != nil {
		t.Fatal(err)
	}

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	client, err := NewClient("127.0.0.1", config.ConnectionSettings{
		Scheme: "https", Port: port, TimeoutSeconds: 5, Retries: 0, Workers: 2,
		UserName: "admin", Password: "pw", CAFilePath: caPath, AuthMode: config.AuthBasic,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if _, err := client.GetJSON(context.Background(), "/redfish/v1/", false, nil); err != nil {
		t.Fatalf("expected custom CA + intermediate chain verification to succeed, got: %v", err)
	}
}

func TestDefaultAuthModeBasicAndAutoFallbackOn403(t *testing.T) {
	if got := config.Default().AuthMode; got != config.AuthBasic {
		t.Fatalf("expected Default().AuthMode to be %q, got %q", config.AuthBasic, got)
	}
	var gotProtoMajor int
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/SessionService/Sessions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Auth-Token", "bad-token")
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("/redfish/v1/", func(w http.ResponseWriter, r *http.Request) {
		gotProtoMajor = r.ProtoMajor
		if r.Header.Get("X-Auth-Token") != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"Id":"Root"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	client, err := NewClient(u.Hostname(), config.ConnectionSettings{
		Scheme: "http", Port: port, TimeoutSeconds: 5, Retries: 0, Workers: 2,
		UserName: "admin", Password: "pw", AuthMode: config.AuthAuto,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if _, err := client.GetJSON(context.Background(), "/redfish/v1/", false, nil); err != nil {
		t.Fatalf("expected AuthAuto to fall back to Basic Auth on 403, got: %v", err)
	}
	if gotProtoMajor != 1 {
		t.Fatalf("expected HTTP/1.1, got HTTP/%d", gotProtoMajor)
	}
}

func TestCollectLogsReadsLinksOriginOfCondition(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc(HgxLogEntriesURL, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Members": []map[string]any{
				{
					"@odata.id": "/redfish/v1/Systems/HGX_Baseboard_0/LogServices/EventLog/Entries/999",
					"Id":        "999",
					"Created":   "2026-12-23T12:40:16+00:00",
					"Severity":  "Critical",
					"Message":   "NVSwitch SMBPBI server is online.",
					"Links": map[string]any{
						"OriginOfCondition": map[string]any{
							"@odata.id": "/redfish/v1/Chassis/HGX_NVSwitch_0",
						},
					},
				},
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	client, err := NewClient(u.Hostname(), config.ConnectionSettings{
		Scheme: "http", Port: port, TimeoutSeconds: 5, Retries: 0, Workers: 2,
		UserName: "admin", Password: "pw", AuthMode: config.AuthBasic,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	svc := NewService(client)
	res, err := svc.CollectLogs(context.Background(), "hgx", LogFilter{}, 50, "", nil)
	if err != nil {
		t.Fatalf("CollectLogs hgx failed: %v", err)
	}
	if len(res.Records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(res.Records))
	}
	want := "/redfish/v1/Chassis/HGX_NVSwitch_0"
	if res.Records[0].Origin != want {
		t.Fatalf("expected Origin %q, got %q", want, res.Records[0].Origin)
	}
}

func TestDiscoverBmcAndHgxBmcResetTargets(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/Managers/Self", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("/redfish/v1/Managers/HGX_BMC_0", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	client, err := NewClient(u.Hostname(), config.ConnectionSettings{
		Scheme: "http", Port: port, TimeoutSeconds: 5, Retries: 0, Workers: 2,
		UserName: "admin", Password: "pw", AuthMode: config.AuthBasic,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	svc := NewService(client)

	makeManager := func(urlPath string) OwnerResource {
		return OwnerResource{
			Kind: "Managers",
			URL:  urlPath,
			Data: map[string]any{
				"Actions": map[string]any{
					"#Manager.Reset": map[string]any{"target": urlPath + "/Actions/Manager.Reset"},
				},
			},
		}
	}
	makeSystem := func(urlPath string) OwnerResource {
		return OwnerResource{
			Kind: "Systems",
			URL:  urlPath,
			Data: map[string]any{
				"Actions": map[string]any{
					"#ComputerSystem.Reset": map[string]any{"target": urlPath + "/Actions/ComputerSystem.Reset"},
				},
			},
		}
	}

	// Case 1: Full HGX server with HGX_BMC_0, HGX_FabricManager_0, Self
	ownersHGX := []OwnerResource{
		makeManager("/redfish/v1/Managers/HGX_BMC_0"),
		makeManager("/redfish/v1/Managers/HGX_FabricManager_0"),
		makeManager("/redfish/v1/Managers/Self"),
		makeSystem("/redfish/v1/Systems/HGX_Baseboard_0"),
		makeSystem("/redfish/v1/Systems/Self"),
	}
	if got := svc.DiscoverBmcResetTarget(context.Background(), ownersHGX); got != "/redfish/v1/Managers/Self/Actions/Manager.Reset" {
		t.Fatalf("DiscoverBmcResetTarget = %q, want Self", got)
	}
	if got := svc.DiscoverHgxBmcResetTarget(context.Background(), ownersHGX); got != "/redfish/v1/Managers/HGX_BMC_0/Actions/Manager.Reset" {
		t.Fatalf("DiscoverHgxBmcResetTarget = %q, want HGX_BMC_0", got)
	}
	if got := DiscoverPowerResetTarget(ownersHGX); got != "/redfish/v1/Systems/Self/Actions/ComputerSystem.Reset" {
		t.Fatalf("DiscoverPowerResetTarget = %q, want Self", got)
	}

	// Case 2: Self absent, only HGX_BMC_0 and HGX_FabricManager_0 exist -> host BMC reset must be empty
	ownersNoSelf := []OwnerResource{
		makeManager("/redfish/v1/Managers/HGX_BMC_0"),
		makeManager("/redfish/v1/Managers/HGX_FabricManager_0"),
	}
	if got := svc.DiscoverBmcResetTarget(context.Background(), ownersNoSelf); got != "" {
		t.Fatalf("DiscoverBmcResetTarget without Self = %q, want empty", got)
	}

	// Case 3: Non-HGX server -> HGX BMC reset must be empty
	ownersPlain := []OwnerResource{
		makeManager("/redfish/v1/Managers/Self"),
	}
	if got := svc.DiscoverHgxBmcResetTarget(context.Background(), ownersPlain); got != "" {
		t.Fatalf("DiscoverHgxBmcResetTarget on non-HGX = %q, want empty", got)
	}
}

func TestExtractEditableFieldsAndBuildPatchPayload(t *testing.T) {
	data := map[string]any{
		"@odata.id":   "/redfish/v1/Systems/Self",
		"@odata.etag": `"etag-1"`,
		"Id":          "Self",
		"Name":        "System",
		"IndicatorLED": "Off",
		"IndicatorLED@Redfish.AllowableValues": []any{"Lit", "Blinking", "Off"},
		"Boot": map[string]any{
			"BootSourceOverrideEnabled":                          "Disabled",
			"BootSourceOverrideEnabled@Redfish.AllowableValues": []any{"Disabled", "Once", "Continuous"},
		},
		"ServiceEnabled": true,
		"MaxCount":       float64(10),
		"AssetTag":       "OLD-TAG",
		"Links": map[string]any{
			"Chassis": []any{map[string]any{"@odata.id": "/redfish/v1/Chassis/Self"}},
		},
		"Memory": map[string]any{"@odata.id": "/redfish/v1/Systems/Self/Memory"},
	}

	res := &Resource{
		URL:     "https://bmc/redfish/v1/Systems/Self",
		Headers: map[string]string{"Allow": "GET, PATCH", "ETag": `"etag-1"`},
		Data:    data,
	}
	target, etag, allow := ResolvePatchTarget(res)
	if target != res.URL || etag != `"etag-1"` || !allow {
		t.Fatalf("ResolvePatchTarget unexpected: target=%q etag=%q allow=%v", target, etag, allow)
	}

	// Verify @Redfish.Settings.SettingsObject fallback when Allow omits PATCH
	biosRes := &Resource{
		URL:     "https://bmc/redfish/v1/Systems/Self/Bios",
		Headers: map[string]string{"Allow": "GET"},
		Data: map[string]any{
			"@Redfish.Settings": map[string]any{
				"SettingsObject": map[string]any{"@odata.id": "/redfish/v1/Systems/Self/Bios/SD"},
			},
		},
	}
	bTarget, _, bAllow := ResolvePatchTarget(biosRes)
	if bTarget != "/redfish/v1/Systems/Self/Bios/SD" || !bAllow {
		t.Fatalf("expected SettingsObject fallback, got target=%q allow=%v", bTarget, bAllow)
	}

	fields := ExtractEditableFields(data)
	edits := make([]FieldEdit, len(fields))
	for i, f := range fields {
		edits[i] = FieldEdit{BoolVal: f.OrigBool, TextVal: f.OrigText}
		switch f.Key {
		case "IndicatorLED":
			if f.Kind != "enum" || len(f.Allowable) != 3 {
				t.Fatalf("expected enum IndicatorLED with 3 options, got %+v", f)
			}
			edits[i].TextVal = "Lit"
		case "ServiceEnabled":
			edits[i].BoolVal = false
		case "MaxCount":
			edits[i].TextVal = "25"
		case "Boot.BootSourceOverrideEnabled":
			edits[i].TextVal = "Once"
		}
	}
	payload, changed, err := BuildPatchPayload(fields, edits)
	if err != nil {
		t.Fatalf("BuildPatchPayload failed: %v", err)
	}
	if changed != 4 {
		t.Fatalf("expected 4 changed fields, got %d (%s)", changed, string(payload))
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("invalid patch JSON: %v", err)
	}
	if decoded["IndicatorLED"] != "Lit" || decoded["ServiceEnabled"] != false || decoded["MaxCount"] != float64(25) {
		t.Fatalf("unexpected patch payload: %v", decoded)
	}
	bootMap, ok := decoded["Boot"].(map[string]any)
	if !ok || bootMap["BootSourceOverrideEnabled"] != "Once" {
		t.Fatalf("expected nested Boot patch, got %v", decoded)
	}
}

func TestClientPatchWithETagAnd412Retry(t *testing.T) {
	var attempts int32
	var gotAuth, gotMatch string
	mux := http.NewServeMux()
	mux.HandleFunc("/redfish/v1/Systems/Self", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		n := atomic.AddInt32(&attempts, 1)
		gotAuth = r.Header.Get("Authorization")
		gotMatch = r.Header.Get("If-Match")
		if n == 1 {
			w.WriteHeader(http.StatusPreconditionFailed)
			_, _ = w.Write([]byte(`{"error":{"message":"ETag mismatch"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"@Message.ExtendedInfo":[{"Message":"Settings updated"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	client, err := NewClient(u.Hostname(), config.ConnectionSettings{
		Scheme: "http", Port: port, TimeoutSeconds: 5, Retries: 0, Workers: 2,
		UserName: "admin", Password: "pw", AuthMode: config.AuthBasic,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	res, err := client.Patch(context.Background(), "/redfish/v1/Systems/Self", []byte(`{"IndicatorLED":"Lit"}`), `"stale"`)
	if err != nil {
		t.Fatalf("Patch failed: %v", err)
	}
	if atomic.LoadInt32(&attempts) != 2 || gotMatch != "*" {
		t.Fatalf("expected 412 retry with If-Match: *, got attempts=%d match=%q", attempts, gotMatch)
	}
	if !strings.HasPrefix(gotAuth, "Basic ") {
		t.Fatalf("expected Basic auth header, got %q", gotAuth)
	}
	if msg := ExtendedInfoMessage(res.Data); msg != "Settings updated" {
		t.Fatalf("expected ExtendedInfoMessage %q, got %q", "Settings updated", msg)
	}
}

func TestEthernetInterfaceStaticIPAndReadOnlyFields(t *testing.T) {
	bond0 := map[string]any{
		"@odata.type":         "#EthernetInterface.v1_6_2.EthernetInterface",
		"Id":                  "bond0",
		"HostName":            "BMC-01",
		"PermanentMACAddress": "10:FF:E0:BE:7B:A9",
		"DHCPv4":              map[string]any{"DHCPEnabled": true},
		"DHCPv6":              map[string]any{"OperatingMode": "Stateless"},
		"IPv4Addresses": []any{
			map[string]any{
				"Address":       "10.141.50.8",
				"AddressOrigin": "DHCP",
				"SubnetMask":    "255.255.255.0",
				"Gateway":       "10.141.50.254",
			},
		},
		"StaticNameServers": []any{"223.5.5.5", "114.114.114.114", nil},
		"NameServers":       []any{"223.5.5.5", "114.114.114.114"},
		"IPv6DefaultGateway": nil,
	}

	fields := ExtractEditableFields(bond0)
	byKey := make(map[string]EditableField, len(fields))
	edits := make([]FieldEdit, len(fields))
	for i, f := range fields {
		byKey[f.Key] = f
		edits[i] = FieldEdit{BoolVal: f.OrigBool, TextVal: f.OrigText}
		switch f.Key {
		case "IPv4StaticAddresses[0].Address":
			edits[i].TextVal = "10.141.50.99"
		case "StaticNameServers":
			edits[i].TextVal = "8.8.8.8, 1.1.1.1"
		}
	}

	if f, ok := byKey["IPv4StaticAddresses[0].Address"]; !ok || f.ReadOnly || f.OrigText != "10.141.50.8" {
		t.Fatalf("expected editable prefilled static IPv4 address, got %+v (ok=%v)", f, ok)
	}
	if f, ok := byKey["DHCPv6.OperatingMode"]; !ok || f.ReadOnly || f.Kind != "enum" {
		t.Fatalf("expected enum DHCPv6.OperatingMode, got %+v (ok=%v)", f, ok)
	}
	if f, ok := byKey["PermanentMACAddress"]; !ok || !f.ReadOnly {
		t.Fatalf("expected PermanentMACAddress to be read-only, got %+v (ok=%v)", f, ok)
	}
	if f, ok := byKey["NameServers"]; !ok || !f.ReadOnly {
		t.Fatalf("expected NameServers to be read-only, got %+v (ok=%v)", f, ok)
	}
	if f, ok := byKey["IPv6DefaultGateway"]; !ok || f.ReadOnly {
		t.Fatalf("expected nullable IPv6DefaultGateway to be editable, got %+v (ok=%v)", f, ok)
	}

	payload, changed, err := BuildPatchPayload(fields, edits)
	if err != nil {
		t.Fatalf("BuildPatchPayload failed: %v", err)
	}
	if changed < 2 {
		t.Fatalf("expected at least 2 changes, got %d", changed)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if dhcp, ok := decoded["DHCPv4"].(map[string]any); !ok || dhcp["DHCPEnabled"] != false {
		t.Fatalf("expected auto DHCPv4.DHCPEnabled=false when setting static IP, got %v", decoded)
	}
	staticArr, ok := decoded["IPv4StaticAddresses"].([]any)
	if !ok || len(staticArr) != 1 {
		t.Fatalf("expected IPv4StaticAddresses array, got %v", decoded)
	}
	obj := staticArr[0].(map[string]any)
	if obj["Address"] != "10.141.50.99" || obj["SubnetMask"] != "255.255.255.0" || obj["Gateway"] != "10.141.50.254" {
		t.Fatalf("unexpected static IPv4 object: %v", obj)
	}
	sns, ok := decoded["StaticNameServers"].([]any)
	if !ok || len(sns) != 2 || sns[0] != "8.8.8.8" || sns[1] != "1.1.1.1" {
		t.Fatalf("unexpected StaticNameServers: %v", decoded["StaticNameServers"])
	}
}
