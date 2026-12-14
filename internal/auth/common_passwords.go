package auth

import "strings"

// commonPasswords holds a compact denylist of top leaked/trivial passwords (>=10 chars or lowercased match).
var commonPasswords = map[string]struct{}{
	"password123": {}, "password1234": {}, "password12345": {}, "password!1": {},
	"p@ssword123": {}, "passw0rd123": {}, "qwerty12345": {}, "qwertyuiop": {},
	"qwertyuiop1": {}, "1234567890": {}, "123456789a": {}, "0123456789": {},
	"admin12345": {}, "administrator": {}, "admin@1234": {}, "root123456": {},
	"letmein123": {}, "letmein1234": {}, "welcome123": {}, "welcome1234": {},
	"changeme123": {}, "changeme1234": {}, "iloveyou12": {}, "iloveyou123": {},
	"princess12": {}, "sunshine12": {}, "football12": {}, "baseball12": {},
	"monkey1234": {}, "dragon1234": {}, "master1234": {}, "michael123": {},
	"shadow1234": {}, "ashley1234": {}, "bailey1234": {}, "jennifer12": {},
	"superman12": {}, "trustno123": {}, "freedom123": {}, "whatever12": {},
	"testuser12": {}, "simplecms1": {}, "simplecms123": {}, "abc1234567": {},
	"abcd123456": {}, "1qaz2wsx3edc": {}, "1q2w3e4r5t": {}, "zaq12wsx3edc": {},
	"qazwsxedc1": {}, "111111111a": {}, "000000000a": {}, "aaaa111122": {},
	"summer2024": {}, "summer2025": {}, "summer2026": {}, "winter2024": {},
	"winter2025": {}, "winter2026": {}, "spring2025": {}, "spring2026": {},
	"autumn2025": {}, "autumn2026": {}, "january123": {}, "december12": {},
	"starwars12": {}, "matrix1234": {}, "cyberpunk1": {}, "cyberpunk2077": {},
	"hacker1234": {}, "security12": {}, "localhost1": {}, "secretpass1": {},
	"correcthorse": {}, "mysecret12": {}, "testpass12": {}, "demouser12": {},
}

// IsCommonPassword reports whether password matches the built-in compromised/common password denylist.
func IsCommonPassword(password string) bool {
	norm := strings.ToLower(strings.TrimSpace(password))
	if norm == "" {
		return false
	}
	_, found := commonPasswords[norm]
	return found
}
