package awssms

import (
	"regexp"
	"strings"
)

// e164Regex matches a fully-formed E.164 number: + followed by 7–15 digits, no leading zero after +.
var e164Regex = regexp.MustCompile(`^\+[1-9]\d{6,14}$`)

// NormalizeToE164 combines a dial code and a local phone number into E.164 format.
//
//	NormalizeToE164("+91", "9876543210") → "+919876543210"
//	NormalizeToE164("91",  "9876543210") → "+919876543210"
//	NormalizeToE164("",    "9876543210") → "+919876543210"  // defaults to +91
func NormalizeToE164(dialCode, phone string) string {
	dialCode = strings.TrimSpace(dialCode)
	phone = strings.TrimLeft(strings.TrimSpace(phone), "0")
	if dialCode == "" {
		dialCode = "+91"
	}
	if !strings.HasPrefix(dialCode, "+") {
		dialCode = "+" + dialCode
	}
	return dialCode + phone
}

// ValidatePhone returns nil if e164 is a syntactically valid E.164 number.
// A leading + is added automatically if missing before checking.
func ValidatePhone(e164 string) error {
	n := strings.TrimSpace(e164)
	if n == "" {
		return ErrInvalidPhone
	}
	if !strings.HasPrefix(n, "+") {
		n = "+" + n
	}
	if !e164Regex.MatchString(n) {
		return ErrInvalidPhone
	}
	return nil
}
