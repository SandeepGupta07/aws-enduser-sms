# aws-enduser-sms

[![Go Reference](https://pkg.go.dev/badge/github.com/SandeepGupta07/aws-enduser-sms.svg)](https://pkg.go.dev/github.com/SandeepGupta07/aws-enduser-sms)
[![Go Report Card](https://goreportcard.com/badge/github.com/SandeepGupta07/aws-enduser-sms)](https://goreportcard.com/report/github.com/SandeepGupta07/aws-enduser-sms)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

Minimal Go client for sending SMS via **AWS End User Messaging** (Pinpoint SMS Voice V2).

Supports:
- Transactional messages (`SendSMS`)
- OTP delivery with a configurable template (`SendOTP`)
- DLT fields (`SenderID`, `EntityID`, `TemplateID`) required for India
- Automatic SigV4 request signing
- Configurable retries with backoff
- Concurrency-safe — one client shared across goroutines

## Installation

```bash
go get github.com/SandeepGupta07/aws-enduser-sms
```

Requires Go 1.23+.

## Quick start

```go
import awssms "github.com/SandeepGupta07/aws-enduser-sms"

client, err := awssms.New(awssms.Config{
    AccessKey: os.Getenv("AWS_SMS_ACCESS_KEY"),
    SecretKey: os.Getenv("AWS_SMS_SECRET_KEY"),
    Region:    "ap-south-1",

    // DLT fields — required for India
    SenderID:   "MYAPP",
    EntityID:   os.Getenv("AWS_SMS_ENTITY_ID"),
    TemplateID: os.Getenv("AWS_SMS_TEMPLATE_ID"),
})
if err != nil {
    log.Fatal(err)
}

// Send an OTP
phone := awssms.NormalizeToE164("+91", "9876543210") // → "+919876543210"
err = client.SendOTP(ctx, phone, "483920")

// Send an arbitrary transactional message
err = client.SendSMS(ctx, phone, "Your order has shipped.")
```

## Configuration

| Field | Required | Description |
|-------|----------|-------------|
| `AccessKey` | Yes | AWS access key ID |
| `SecretKey` | Yes | AWS secret access key |
| `Region` | Yes | AWS region, e.g. `ap-south-1` |
| `SenderID` | India | Alphanumeric sender ID registered with DLT |
| `EntityID` | India | DLT principal entity ID |
| `TemplateID` | India | DLT template ID |
| `OTPTemplate` | No | `fmt` string with one `%s` for the OTP code. Defaults to a generic message. |
| `Timeout` | No | HTTP timeout per attempt. Default: 15s |
| `MaxRetries` | No | Total send attempts. Default: 3 |
| `HTTPClient` | No | Custom `*http.Client` (useful for testing or custom transports) |
| `EndpointURL` | No | Override the AWS endpoint URL (for testing only) |

## Phone number helpers

```go
// Combine a dial code + local number into E.164
awssms.NormalizeToE164("+91", "9876543210") // "+919876543210"
awssms.NormalizeToE164("1",  "5551234567") // "+15551234567"

// Validate an E.164 number
err := awssms.ValidatePhone("+919876543210")
```

## Error types

```go
awssms.ErrInvalidConfig  // missing/invalid config fields
awssms.ErrInvalidPhone   // phone not in E.164 format
awssms.ErrSendFailed     // AWS API returned non-2xx or signing failed
```

Use `errors.Is` for matching:

```go
if errors.Is(err, awssms.ErrSendFailed) { ... }
```

## Manual test binary

```bash
AWS_SMS_ACCESS_KEY=xxx \
AWS_SMS_SECRET_KEY=xxx \
AWS_PINPOINT_REGION=ap-south-1 \
AWS_SMS_SENDER_ID=MYAPP \
AWS_SMS_ENTITY_ID=xxx \
AWS_SMS_TEMPLATE_ID=xxx \
go run ./cmd/send -phone +910000000000 -otp 482910
```

## License

MIT — see [LICENSE](LICENSE).
