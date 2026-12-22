package httpapi

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	sessionCookie = "__Host-pdr_session"
	browserCookie = "__Host-pdr_browser"
	maxBodyBytes  = 16 << 10
)

func (h *handler) sameOrigin(r *http.Request) bool {
	if values, present := r.Header["Origin"]; present {
		return len(values) == 1 && values[0] == h.origin
	}
	values := r.Header.Values("Referer")
	if len(values) != 1 {
		return false
	}
	u, err := url.Parse(values[0])
	return err == nil && u.User == nil && u.Opaque == "" && u.Host != "" && u.Scheme+"://"+u.Host == h.origin
}

func credential(r *http.Request) string { return cookieValue(r, sessionCookie) }
func cookieValue(r *http.Request, name string) string {
	var value string
	count := 0
	for _, cookie := range r.Cookies() {
		if cookie.Name == name {
			count++
			value = cookie.Value
		}
	}
	if count != 1 {
		return ""
	}
	return value
}

func (h *handler) setCookie(w http.ResponseWriter, name, value string, expires time.Time) {
	seconds := int(expires.Sub(h.now()) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: expires.UTC(), MaxAge: seconds})
}

func clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: time.Unix(1, 0).UTC(), MaxAge: -1})
}

func readJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	if r.Body == nil {
		writeError(w, 400, "Supply a JSON object.", nil)
		return false
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		writeError(w, 400, "Supply a JSON object with Content-Type: application/json.", nil)
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	// Decode fields separately to reject duplicate top-level keys as well as
	// unknown keys. All v1 write payloads are flat objects with scalar values.
	first, err := decoder.Token()
	if err != nil || first != json.Delim('{') {
		writeError(w, 400, "Supply a valid JSON object.", nil)
		return false
	}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			writeError(w, 400, "Supply a valid JSON object.", nil)
			return false
		}
		name, ok := key.(string)
		if !ok {
			writeError(w, 400, "Supply a valid JSON object.", nil)
			return false
		}
		if _, exists := fields[name]; exists {
			writeError(w, 400, "Do not repeat JSON fields.", map[string]string{name: "Supply the field only once."})
			return false
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			writeError(w, 400, "Supply a valid JSON object.", nil)
			return false
		}
		fields[name] = value
	}
	if _, err := decoder.Token(); err != nil {
		writeError(w, 400, "Supply a valid JSON object.", nil)
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeError(w, 400, "Supply only one JSON object.", nil)
		return false
	}
	data, _ := json.Marshal(fields)
	strict := json.NewDecoder(strings.NewReader(string(data)))
	strict.DisallowUnknownFields()
	if err := strict.Decode(target); err != nil {
		writeError(w, 400, "Check JSON field names and value types.", nil)
		return false
	}
	return true
}

func emptyBody(w http.ResponseWriter, r *http.Request) bool {
	if r.Body == nil {
		return true
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil || len(strings.TrimSpace(string(data))) != 0 {
		writeError(w, 400, "This request requires an empty body.", nil)
		return false
	}
	return true
}

func uuid(value string) (string, error) {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return "", fmt.Errorf("invalid UUID")
	}
	if data, err := hex.DecodeString(strings.ReplaceAll(value, "-", "")); err != nil || len(data) != 16 {
		return "", fmt.Errorf("invalid UUID")
	}
	return strings.ToLower(value), nil
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	id, err := uuid(r.PathValue(name))
	if err != nil {
		writeError(w, 400, "Check the identifier.", map[string]string{name: "Supply a UUID."})
		return "", false
	}
	return id, true
}

func validAnswer(w http.ResponseWriter, position *int, unsure *bool) bool {
	fields := map[string]string{}
	if position == nil || *position < 1 || *position > 5 {
		fields["answer_position"] = "Select an answer position from 1 to 5."
	}
	if unsure == nil {
		fields["unsure"] = "Supply true or false."
	}
	if len(fields) != 0 {
		writeError(w, 400, "Check the answer.", fields)
		return false
	}
	return true
}
