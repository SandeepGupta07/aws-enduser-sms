// Package awssms provides a minimal client for sending SMS via AWS End User Messaging
// (Pinpoint SMS Voice V2). It supports transactional messages and OTP delivery with
// DLT fields (SenderID, EntityID, TemplateID) required for India.
//
// Usage:
//
//	client, err := awssms.New(awssms.Config{
//	    AccessKey: "AKIAXXXXXXXX",
//	    SecretKey: "xxxxxxxx",
//	    Region:    "ap-south-1",
//	    SenderID:  "MYAPP",
//	    EntityID:  "1234567890",
//	    TemplateID: "1234567890",
//	    OTPTemplate: "Your OTP is %s. Valid for 10 minutes.",
//	})
//	if err != nil { ... }
//
//	phone := awssms.NormalizeToE164("+91", "9876543210")
//	err = client.SendOTP(ctx, phone, "483920")
package awssms

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
)

const (
	endpointFmt        = "https://sms-voice.%s.amazonaws.com/v1/sms-voice/text/send"
	amzTarget          = "PinpointSMSVoiceV2.SendTextMessage"
	contentType        = "application/x-amz-json-1.0"
	defaultOTPTemplate = "Your OTP is %s. Valid for 10 minutes. Do not share it with anyone."
	defaultTimeout     = 15 * time.Second
	defaultMaxRetries  = 3
	retryBaseDelay     = time.Second
	retryMaxDelay      = 10 * time.Second
)

// Config holds all settings for the SMS client.
type Config struct {
	// Required
	AccessKey string // AWS access key ID
	SecretKey string // AWS secret access key
	Region    string // AWS region, e.g. "ap-south-1" or "us-east-1"

	// DLT fields — mandatory for India, optional elsewhere
	SenderID   string // Alphanumeric sender ID registered with DLT, e.g. "MYAPP"
	EntityID   string // DLT principal entity ID
	TemplateID string // DLT template ID

	// OTPTemplate is the fmt string used by SendOTP. Must contain exactly one %s.
	// Defaults to a generic message if empty.
	OTPTemplate string

	// Optional tuning
	Timeout    time.Duration // HTTP timeout per attempt. Default: 15s.
	MaxRetries int           // Total send attempts. Default: 3.

	// EndpointURL overrides the AWS endpoint URL. Intended for testing only.
	EndpointURL string

	// HTTPClient overrides the default HTTP client. Useful for custom transports or testing.
	HTTPClient *http.Client
}

// Client sends SMS via AWS End User Messaging (Pinpoint SMS Voice V2).
// All methods are safe for concurrent use.
type Client struct {
	cfg    Config
	http   *http.Client
	awsCfg aws.Config
	mu     sync.RWMutex
}

// sendTextPayload is the JSON body for the SMS Voice V2 SendTextMessage API.
type sendTextPayload struct {
	DestinationPhoneNumber string `json:"DestinationPhoneNumber"`
	MessageBody            string `json:"MessageBody"`
	MessageType            string `json:"MessageType"`
	SenderId               string `json:"SenderId,omitempty"`
	EntityId               string `json:"EntityId,omitempty"`
	TemplateId             string `json:"TemplateId,omitempty"`
}

// New creates and validates a new Client. Returns ErrInvalidConfig when
// required fields (AccessKey, SecretKey, Region) are missing.
func New(cfg Config) (*Client, error) {
	if cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, fmt.Errorf("%w: AccessKey and SecretKey are required", ErrInvalidConfig)
	}
	if cfg.Region == "" {
		return nil, fmt.Errorf("%w: Region is required", ErrInvalidConfig)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	if cfg.MaxRetries <= 0 {
		cfg.MaxRetries = defaultMaxRetries
	}
	if cfg.OTPTemplate == "" {
		cfg.OTPTemplate = defaultOTPTemplate
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: cfg.Timeout}
	}

	return &Client{
		cfg:  cfg,
		http: httpClient,
	}, nil
}

// SendOTP sends an OTP code using the configured OTPTemplate.
// phone must be E.164 format — use NormalizeToE164 if you have a dial code + local number.
func (c *Client) SendOTP(ctx context.Context, phone, otp string) error {
	if err := ValidatePhone(phone); err != nil {
		return err
	}
	if otp == "" {
		return fmt.Errorf("%w: OTP cannot be empty", ErrInvalidConfig)
	}
	c.mu.RLock()
	tpl := c.cfg.OTPTemplate
	c.mu.RUnlock()
	return c.send(ctx, phone, fmt.Sprintf(tpl, otp))
}

// SendSMS sends an arbitrary transactional message to phone (E.164 format).
func (c *Client) SendSMS(ctx context.Context, phone, message string) error {
	if err := ValidatePhone(phone); err != nil {
		return err
	}
	if message == "" {
		return fmt.Errorf("%w: message cannot be empty", ErrInvalidConfig)
	}
	return c.send(ctx, phone, message)
}

func (c *Client) send(ctx context.Context, phone, message string) error {
	c.mu.RLock()
	cfg := c.cfg
	c.mu.RUnlock()

	payload := sendTextPayload{
		DestinationPhoneNumber: phone,
		MessageBody:            message,
		MessageType:            "TRANSACTIONAL",
		SenderId:               cfg.SenderID,
		EntityId:               cfg.EntityID,
		TemplateId:             cfg.TemplateID,
	}
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}

	awsCfg, err := c.loadAWSConfig(ctx)
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}
	creds, err := awsCfg.Credentials.Retrieve(ctx)
	if err != nil {
		return fmt.Errorf("%w: retrieve credentials: %s", ErrSendFailed, err)
	}

	endpoint := cfg.EndpointURL
	if endpoint == "" {
		endpoint = fmt.Sprintf(endpointFmt, cfg.Region)
	}

	signer := v4.NewSigner()
	hash := sha256.Sum256(jsonData)
	payloadHash := hex.EncodeToString(hash[:])

	var lastErr error
	for attempt := 0; attempt < cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			delay := retryBaseDelay * time.Duration(attempt)
			if delay > retryMaxDelay {
				delay = retryMaxDelay
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(jsonData))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("X-Amz-Target", amzTarget)
		// Pre-escape path for SigV4 canonical URI matching.
		if req.URL != nil {
			req.URL.Opaque = "//" + req.URL.Host + "/v1/sms-voice/text/send"
		}

		if err = signer.SignHTTP(ctx, creds, req, payloadHash, "sms-voice", cfg.Region, time.Now()); err != nil {
			lastErr = fmt.Errorf("%w: sign request: %s", ErrSendFailed, err)
			continue
		}

		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		lastErr = fmt.Errorf("%w: status %d: %s", ErrSendFailed, resp.StatusCode, body)
	}
	return lastErr
}

// loadAWSConfig initialises the AWS SDK config once and caches it (double-checked locking).
func (c *Client) loadAWSConfig(ctx context.Context) (aws.Config, error) {
	c.mu.RLock()
	if c.awsCfg.Region != "" {
		cfg := c.awsCfg
		c.mu.RUnlock()
		return cfg, nil
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.awsCfg.Region != "" {
		return c.awsCfg, nil
	}

	cfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(c.cfg.Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			c.cfg.AccessKey,
			c.cfg.SecretKey,
			"",
		)),
	)
	if err != nil {
		return aws.Config{}, err
	}
	c.awsCfg = cfg
	return cfg, nil
}
