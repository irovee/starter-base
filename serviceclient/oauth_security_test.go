package serviceclient

import (
	"context"
	"net/http"
	"testing"
)

func TestClientCredentialsTokenSourceRejectsResponseDriftWithoutLeakingBody(t *testing.T) {
	httpClient := &http.Client{Transport: handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"secret-token","token_type":"Bearer","expires_in":300,"unexpected":true}`))
	})}}
	source, err := NewClientCredentialsTokenSource(ClientCredentialsConfig{TokenURL: "https://auth.internal/oauth/token", ClientID: "client", ClientSecret: "client-secret", HTTPClient: httpClient})
	if err != nil {
		t.Fatal(err)
	}
	if token, err := source.TokenFor(context.Background(), TokenRequest{Audience: "document-api", Scopes: []string{"document.onboarding_source.verify"}}); err == nil || token != "" {
		t.Fatalf("token=%q err=%v", token, err)
	}
}

func TestServiceClientInvalidatesRejectedCachedCredentialWithoutReplay(t *testing.T) {
	var tokenCalls, businessCalls int
	tokenClient := &http.Client{Transport: handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		tokenCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"token","token_type":"Bearer","expires_in":300}`))
	})}}
	targetClient := &http.Client{Transport: handlerRoundTripper{handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { businessCalls++; w.WriteHeader(http.StatusUnauthorized) })}}
	source, _ := NewClientCredentialsTokenSource(ClientCredentialsConfig{TokenURL: "https://auth.internal/oauth/token", ClientID: "client", ClientSecret: "secret", HTTPClient: tokenClient})
	factory, _ := NewFactory(Config{HTTPClient: targetClient, TokenSource: source, Targets: []Target{{Name: "document", BaseURL: "https://document.internal", Audience: "document-api", Scopes: []string{"document.verify"}}}})
	client, _ := factory.Client("document")
	response, err := client.Do(context.Background(), http.MethodPost, "/verify", nil)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if tokenCalls != 1 || businessCalls != 1 {
		t.Fatalf("token=%d business=%d", tokenCalls, businessCalls)
	}
	response, err = client.Do(context.Background(), http.MethodPost, "/verify", nil)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if tokenCalls != 2 || businessCalls != 2 {
		t.Fatalf("token=%d business=%d", tokenCalls, businessCalls)
	}
}
