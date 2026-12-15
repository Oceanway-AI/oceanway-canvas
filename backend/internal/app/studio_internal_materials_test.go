package app

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

func TestStudioDerivedMaterialRoundTrip(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	if err := db.AutoMigrate(&model.StudioMaterialAuthority{}, &model.StudioMaterialUpload{}, &model.StudioMaterialReference{}); err != nil {
		t.Fatal(err)
	}
	pixels, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+a5l8AAAAASUVORK5CYII=")
	puts, reads, creates, completes := 0, 0, 0, 0
	object := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Platform-Material-Authorization") != "" {
			t.Error("material credential leaked")
		}
		if r.Method == "PUT" {
			puts++
			body, _ := io.ReadAll(r.Body)
			if string(body) != string(pixels) {
				t.Error("wrong upload bytes")
			}
			w.Header().Set("ETag", "fixture-etag")
			return
		}
		reads++
		if r.Header.Get("Range") == "bytes=0-0" {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-0/%d", len(pixels)))
			w.WriteHeader(206)
			w.Write(pixels[:1])
			return
		}
		w.Write(pixels)
	}))
	defer object.Close()
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "127.0.0.1")
	transport := OutboundHTTPClient(time.Second).Transport.(*http.Transport)
	previous := transport.TLSClientConfig
	transport.TLSClientConfig = &tls.Config{RootCAs: object.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs}
	t.Cleanup(func() { transport.CloseIdleConnections(); transport.TLSClientConfig = previous })
	asset := platformclient.Asset{AssetID: "asset-derived", Owner: platformclient.MaterialOwner{Kind: "account", ID: "101"}, Kind: "image", State: "ready", CurrentVersionID: "v1", Version: platformclient.AssetVersion{AssetID: "asset-derived", VersionID: "v1", FileID: "f1"}, File: platformclient.AssetFile{FileID: "f1", SHA256: fmt.Sprintf("%x", sha256.Sum256(pixels)), ByteLength: strconv.Itoa(len(pixels)), ContentType: "image/png", State: "ready"}}
	var command string
	var binding platformclient.Binding
	wrongVersion, publishing := false, true
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Platform-Material-Authorization") != "mat1.test.signature" {
			t.Error("wrong worker grant")
		}
		w.Header().Set("Content-Type", "application/json")
		reply := func(value any) {
			if err := json.NewEncoder(w).Encode(value); err != nil {
				t.Error(err)
			}
		}
		upload := platformclient.UploadSession{Protocol: platformclient.MaterialsProtocol, UploadID: "upload-derived", CommandID: command, State: "ready", Asset: &asset}
		switch {
		case r.Method == "POST" && r.URL.Path == "/internal/materials/upload-sessions":
			creates++
			var in platformclient.UploadCreate
			json.NewDecoder(r.Body).Decode(&in)
			command = in.CommandID
			upload.CommandID = command
			upload.State = "awaiting_upload"
			upload.Asset = nil
			upload.ByteLength = asset.File.ByteLength
			upload.PartSize = asset.File.ByteLength
			upload.Tickets = []platformclient.UploadTicket{{PartNumber: 1, Method: "PUT", URL: object.URL + "/file", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)}}
			reply(upload)
		case strings.HasSuffix(r.URL.Path, "/upload-derived/complete"):
			completes++
			reply(upload)
		case r.URL.Path == "/internal/materials/upload-sessions/upload-derived":
			reply(upload)
		case r.URL.Path == "/internal/materials/bindings":
			if binding.BindingID == "" {
				w.WriteHeader(404)
				return
			}
			reply(binding)
		case r.Method == "POST" && r.URL.Path == "/internal/materials/assets/asset-derived/bindings":
			var in platformclient.BindingRequest
			json.NewDecoder(r.Body).Decode(&in)
			binding = platformclient.Binding{BindingID: "b1", AssetID: asset.AssetID, VersionID: asset.Version.VersionID, TargetApp: "studio", TargetType: in.TargetType, TargetID: in.TargetID, Slot: in.Slot, State: "pending"}
			reply(binding)
		case r.URL.Path == "/internal/materials/bindings/b1/confirm":
			binding.State = "active"
			reply(binding)
		case r.URL.Path == "/internal/materials/access":
			var in platformclient.AccessRequest
			json.NewDecoder(r.Body).Decode(&in)
			item := in.Items[0]
			if publishing {
				reply(platformclient.AccessResponse{Protocol: platformclient.MaterialsProtocol, Results: []platformclient.AccessResult{{
					ItemID: item.ItemID, Status: "error", Error: &platformclient.MaterialError{Code: "materials_variant_not_ready", Retryable: true, RequestID: "pending-original"},
				}}})
				return
			}
			version := item.VersionID
			if wrongVersion {
				version = "foreign"
			}
			reply(platformclient.AccessResponse{Protocol: platformclient.MaterialsProtocol, Results: []platformclient.AccessResult{{ItemID: item.ItemID, Status: "ready", AssetID: item.AssetID, VersionID: version, FileID: "f1", RequestedVariant: "original", ActualVariant: "original", Revision: "fixed-file", URL: object.URL + "/file", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339), RefreshAt: time.Now().Add(30 * time.Minute).Format(time.RFC3339)}}})
		default:
			t.Errorf("unexpected route %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer api.Close()
	env := map[string]string{"STUDIO_PLATFORM_ORIGIN": api.URL, "STUDIO_PLATFORM_PRODUCT_KEY": "fixture.secret", "STUDIO_PUBLIC_ORIGIN": "https://studio.example.test", "STUDIO_PLATFORM_SESSION_HOSTS": "studio.example.test", "STUDIO_PLATFORM_ALLOWED_ORIGINS": "https://studio.example.test"}
	gateway, err := platformintegration.NewGatewayFromEnv(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	s.studioPlatform = gateway
	encrypted, err := s.encryptSettingSecret("mat1.test.signature")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.StudioMaterialAuthority{SessionHash: "test", UserID: "101", AuthorizationEncrypted: encrypted, ExpiresAt: time.Now().Add(time.Hour), UpdatedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	resource, err := s.uploadStudioDerivedImage("101", "video:tail", pixels, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.uploadStudioDerivedImage("101", "video:tail", pixels, 1, 1)
	if err != nil || again.ID != resource.ID || creates != 1 || puts != 1 || completes != 1 {
		t.Fatalf("duplicate derived upload %v %d %d %d", err, creates, puts, completes)
	}
	if _, _, err = s.OpenResource("101", resource.ID); !errors.Is(err, errStudioMaterialPublishing) || reads != 0 {
		t.Fatalf("unpublished original: reads=%d err=%v", reads, err)
	}
	publishing = false
	_, body, err := s.OpenResource("101", resource.ID)
	if err != nil {
		t.Fatal(err)
	}
	read, err := io.ReadAll(body)
	body.Close()
	if err != nil || string(read) != string(pixels) {
		t.Fatal("wrong original bytes", err)
	}
	stream, err := s.OpenResourceRange("101", resource.ID, "bytes=0-0")
	if err != nil {
		t.Fatal(err)
	}
	stream.Body.Close()
	if stream.StatusCode != 206 {
		t.Fatal("range not preserved")
	}
	wrongVersion = true
	if _, _, err = s.OpenResource("101", resource.ID); err == nil {
		t.Fatal("foreign version read")
	}
	if _, _, err = s.OpenResource("202", resource.ID); err == nil {
		t.Fatal("foreign owner read")
	}
	if reads != 2 {
		t.Fatal("rejected lookup fetched file")
	}
	if _, err = s.studioInternalMaterials(context.Background(), "202"); err == nil {
		t.Fatal("borrowed other owner's grant")
	}
}
