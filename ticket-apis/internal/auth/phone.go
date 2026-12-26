package auth

import (
	"errors"
	"regexp"
	"strings"
)

const countryCode = "+977"

var (
	ErrBadPhone = errors.New("not a Nepal mobile number")
	nepalMobile = regexp.MustCompile(`^\+977(96|97|98)[0-9]{8}$`)
)

// CheckPhone accepts a Nepal mobile number in the form +97798XXXXXXXX, and
// nothing else.
func CheckPhone(phone string) error {
	if !nepalMobile.MatchString(phone) {
		return ErrBadPhone
	}
	return nil
}

// localNumber drops the country code, but only after checking it is 977.
// Otherwise a foreign number could turn into a stranger's number in Nepal.
func localNumber(phone string) (string, error) {
	if err := CheckPhone(phone); err != nil {
		return "", err
	}
	return strings.TrimPrefix(phone, countryCode), nil
}

// MaskPhone is the only form of a phone number that may appear in a log.
func MaskPhone(phone string) string {
	if len(phone) < 8 {
		return "***"
	}
	return phone[:6] + strings.Repeat("*", len(phone)-8) + phone[len(phone)-2:]
}
