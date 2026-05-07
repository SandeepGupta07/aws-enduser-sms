package awssms

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ---- New / Config validation ----

func TestNew_valid(t *testing.T) {
	c, err := New(Config{AccessKey: "key", SecretKey: "secret", Region: "us-east-1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c == nil {
		t.Fatal("expected non-nil client")
	}
}

func TestNew_defaults(t *testing.T) {
	c, _ := New(Config{AccessKey: "k", SecretKey: "s", Region: "us-east-1"})
	if c.cfg.Timeout != defaultTimeout {
		t.Errorf("timeout: got %v want %v", c.cfg.Timeout, defaultTimeout)
	}
	if c.cfg.MaxRetries != defaultMaxRetries {
		t.Errorf("maxRetries: got %d want %d", c.cfg.MaxRetries, defaultMaxRetries)
	}
	if c.cfg.OTPTemplate != defaultOTPTemplate {
		t.Errorf("OTPTemplate: got %q want %q", c.cfg.OTPTemplate, defaultOTPTemplate)
	}
}

func TestNew_missingFields(t *testing.T) {
	cases := []struct {
		name string
		cfg  Config
	}{
		{"no access key", Config{SecretKey: "s", Region: "us-east-1"}},
		{"no secret key", Config{AccessKey: "k", Region: "us-east-1"}},
		{"no region", Config{AccessKey: "k", SecretKey: "s"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New(tc.cfg)
			if !errors.Is(err, ErrInvalidConfig) {
				t.Errorf("expected ErrInvalidConfig, got %v", err)
			}
		})
	}
}

// ---- NormalizeToE164 ----

func TestNormalizeToE164(t *testing.T) {
	cases := []struct {
		dialCode, phone, want string
	}{
		{"+91", "9876543210", "+919876543210"},
		{"91", "9876543210", "+919876543210"},
		{"+1", "5551234567", "+15551234567"},
		{"", "9876543210", "+919876543210"}, // default +91
		{"+91", "09876543210", "+919876543210"}, // leading zero stripped
	}
	for _, tc := range cases {
		got := NormalizeToE164(tc.dialCode, tc.phone)
		if got != tc.want {
			t.Errorf("NormalizeToE164(%q, %q) = %q; want %q", tc.dialCode, tc.phone, got, tc.want)
		}
	}
}

// ---- ValidatePhone ----

func TestValidatePhone(t *testing.T) {
	cases := []struct {
		phone   string
		wantErr bool
	}{
		{"+919876543210", false},
		{"+15551234567", false},
		{"919876543210", false}, // + gets prepended
		{"123", true},           // too short
		{"", true},
		{"+0123456789", true},   // leading zero after +
	}
	for _, tc := range cases {
		err := ValidatePhone(tc.phone)
		if (err != nil) != tc.wantErr {
			t.Errorf("ValidatePhone(%q): err=%v wantErr=%v", tc.phone, err, tc.wantErr)
		}
	}
}

// ---- sendTextPayload JSON omitempty ----

func TestSendTextPayload_omitsEmptyFields(t *testing.T) {
	p := sendTextPayload{
		DestinationPhoneNumber: "+919876543210",
		MessageBody:            "test",
		MessageType:            "TRANSACTIONAL",
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, field := range []string{"SenderId", "EntityId", "TemplateId"} {
		if strings.Contains(s, field) {
			t.Errorf("expected %q to be omitted in JSON when empty, got: %s", field, s)
		}
	}
}

func TestSendTextPayload_includesFieldsWhenSet(t *testing.T) {
	p := sendTextPayload{
		DestinationPhoneNumber: "+919876543210",
		MessageBody:            "test",
		MessageType:            "TRANSACTIONAL",
		SenderId:               "MYAPP",
		EntityId:               "123",
		TemplateId:             "456",
	}
	b, _ := json.Marshal(p)
	s := string(b)
	for _, want := range []string{"MYAPP", "123", "456"} {
		if !strings.Contains(s, want) {
			t.Errorf("expected %q in JSON, got: %s", want, s)
		}
	}
}

// ---- SendOTP / SendSMS input validation ----

func TestSendOTP_invalidPhone(t *testing.T) {
	c, _ := New(Config{AccessKey: "k", SecretKey: "s", Region: "us-east-1"})
	err := c.SendOTP(context.Background(), "bad", "123456")
	if !errors.Is(err, ErrInvalidPhone) {
		t.Errorf("expected ErrInvalidPhone, got %v", err)
	}
}

func TestSendOTP_emptyOTP(t *testing.T) {
	c, _ := New(Config{AccessKey: "k", SecretKey: "s", Region: "us-east-1"})
	err := c.SendOTP(context.Background(), "+919876543210", "")
	if !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("expected ErrInvalidConfig, got %v", err)
	}
}

func TestSendSMS_invalidPhone(t *testing.T) {
	c, _ := New(Config{AccessKey: "k", SecretKey: "s", Region: "us-east-1"})
	err := c.SendSMS(context.Background(), "bad", "hello")
	if !errors.Is(err, ErrInvalidPhone) {
		t.Errorf("expected ErrInvalidPhone, got %v", err)
	}
}

func TestSendSMS_emptyMessage(t *testing.T) {
	c, _ := New(Config{AccessKey: "k", SecretKey: "s", Region: "us-east-1"})
	err := c.SendSMS(context.Background(), "+919876543210", "")
	if !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("expected ErrInvalidConfig, got %v", err)
	}
}

// ---- SendSMS / SendOTP with mock HTTP server ----

func mockClient(handler http.HandlerFunc) (*Client, *httptest.Server) {
	srv := httptest.NewServer(handler)
	c, _ := New(Config{
		AccessKey:   "AKIATEST000000000000",
		SecretKey:   "testsecretkey0000000000000000000000000000",
		Region:      "us-east-1",
		MaxRetries:  1,
		EndpointURL: srv.URL,
	})
	return c, srv
}

func TestSendSMS_success(t *testing.T) {
	c, srv := mockClient(func(w http.ResponseWriter, r *http.Request) {
		// Verify method and content-type
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if ct := r.Header.Get("Content-Type"); ct != contentType {
			t.Errorf("Content-Type: got %q want %q", ct, contentType)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"MessageId":"test-123"}`)
	})
	defer srv.Close()

	err := c.SendSMS(context.Background(), "+919876543210", "Hello from test")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestSendOTP_success(t *testing.T) {
	var gotBody sendTextPayload
	c, srv := mockClient(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"MessageId":"otp-456"}`)
	})
	defer srv.Close()

	err := c.SendOTP(context.Background(), "+919876543210", "482910")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(gotBody.MessageBody, "482910") {
		t.Errorf("OTP not found in message body: %q", gotBody.MessageBody)
	}
	if gotBody.MessageType != "TRANSACTIONAL" {
		t.Errorf("MessageType: got %q want TRANSACTIONAL", gotBody.MessageType)
	}
	if gotBody.DestinationPhoneNumber != "+919876543210" {
		t.Errorf("DestinationPhoneNumber: got %q want +919876543210", gotBody.DestinationPhoneNumber)
	}
}

func TestSendSMS_apiError(t *testing.T) {
	c, srv := mockClient(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"Message":"InvalidParameter"}`)
	})
	defer srv.Close()

	err := c.SendSMS(context.Background(), "+919876543210", "test")
	if !errors.Is(err, ErrSendFailed) {
		t.Errorf("expected ErrSendFailed, got %v", err)
	}
}

func TestSendSMS_contextCancelled(t *testing.T) {
	c, _ := New(Config{
		AccessKey:   "AKIATEST000000000000",
		SecretKey:   "testsecretkey0000000000000000000000000000",
		Region:      "us-east-1",
		MaxRetries:  3,
		EndpointURL: "http://127.0.0.1:19999", // nothing listening
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	err := c.SendSMS(ctx, "+919876543210", "test")
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

func TestSendOTP_customTemplate(t *testing.T) {
	var gotBody sendTextPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c, _ := New(Config{
		AccessKey:   "AKIATEST000000000000",
		SecretKey:   "testsecretkey0000000000000000000000000000",
		Region:      "us-east-1",
		OTPTemplate: "Code: %s — expires in 5 min.",
		MaxRetries:  1,
		EndpointURL: srv.URL,
	})

	_ = c.SendOTP(context.Background(), "+919876543210", "999111")
	want := "Code: 999111 — expires in 5 min."
	if gotBody.MessageBody != want {
		t.Errorf("MessageBody: got %q want %q", gotBody.MessageBody, want)
	}
}
