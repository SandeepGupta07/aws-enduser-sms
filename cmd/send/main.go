// cmd/send is a manual test binary for the aws-enduser-sms package.
// Run with env vars set — see README or .env.example.
//
//	AWS_SMS_ACCESS_KEY=xxx \
//	AWS_SMS_SECRET_KEY=xxx \
//	AWS_PINPOINT_REGION=ap-south-1 \
//	AWS_SMS_SENDER_ID=MYAPP \
//	AWS_SMS_ENTITY_ID=xxx \
//	AWS_SMS_TEMPLATE_ID=xxx \
//	go run ./cmd/send -phone +910000000000 -otp 482910
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	awssms "github.com/SandeepGupta07/aws-enduser-sms"
)

func main() {
	phone := flag.String("phone", "", "E.164 phone number (e.g. +919872175830)")
	otp := flag.String("otp", "482910", "OTP to send")
	dialCode := flag.String("dialcode", "+91", "Dial code if phone is not E.164")
	flag.Parse()

	if *phone == "" {
		log.Fatal("provide -phone flag, e.g. -phone +919872175830")
	}

	// Normalise: if phone doesn't start with +, combine with dialCode
	target := *phone
	if len(target) > 0 && target[0] != '+' {
		target = awssms.NormalizeToE164(*dialCode, target)
	}

	client, err := awssms.New(awssms.Config{
		AccessKey:   mustEnv("AWS_SMS_ACCESS_KEY"),
		SecretKey:   mustEnv("AWS_SMS_SECRET_KEY"),
		Region:      envOr("AWS_PINPOINT_REGION", envOr("AWS_REGION", "ap-south-1")),
		SenderID:    os.Getenv("AWS_SMS_SENDER_ID"),
		EntityID:    os.Getenv("AWS_SMS_ENTITY_ID"),
		TemplateID:  os.Getenv("AWS_SMS_TEMPLATE_ID"),
		OTPTemplate: "Your OTP is %s. Valid for 10 minutes. Do not share it with anyone.",
		MaxRetries:  2,
	})
	if err != nil {
		log.Fatalf("init client: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	fmt.Printf("Sending OTP %q to %s ...\n", *otp, target)
	if err := client.SendOTP(ctx, target, *otp); err != nil {
		log.Fatalf("FAILED: %v", err)
	}
	fmt.Println("SUCCESS: OTP sent.")
}

func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("required env var %s is not set", key)
	}
	return v
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
