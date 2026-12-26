package cassette

import (
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func TestMask_Headers(t *testing.T) {
	ias := Interactions{{
		Request: Request{Headers: http.Header{
			"Authorization": {"Bearer secret-token-value"},
			"X-Api-User":    {"11111111-2222-3333-4444-555555555555"},
			"X-Csrftoken":   {"wJTb2QlG9hUFRY5ej80WhWpvutZMfYSD"},
			"Accept":        {"application/json"},
		}},
		Response: Response{Headers: http.Header{
			"Set-Cookie":   {"sess=0.11111111.2222222222.abcdef0; secure"},
			"Content-Type": {"application/json"},
		}},
	}}

	ias.Mask()

	req, resp := ias[0].Request.Headers, ias[0].Response.Headers

	if got := req.Get("Authorization"); got != "Bearer "+strings.Repeat("*", len("secret-token-value")) {
		t.Errorf("Authorization = %q", got)
	}
	// Shape-preserving: a UUID is replaced by a UUID.
	if got := req.Get("X-Api-User"); got != "00000000-0000-0000-0000-000000000000" {
		t.Errorf("X-Api-User = %q", got)
	}

	// Django's CSRF header, as LeetCode's API reads it.
	if got := req.Get("X-Csrftoken"); got != strings.Repeat("*", 32) {
		t.Errorf("X-Csrftoken = %q", got)
	}

	if got := req.Get("Accept"); got != "application/json" {
		t.Errorf("Accept should be untouched, got %q", got)
	}
	// Response headers are masked too, not just request headers.
	if got := resp.Get("Set-Cookie"); got == "sess=0.11111111.2222222222.abcdef0; secure" {
		t.Error("Set-Cookie was not masked")
	}

	if got := resp.Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type should be untouched, got %q", got)
	}
}

// TestMask_HeadersBasicAuth covers that Basic keeps its scheme visible on
// masking, the same way Bearer already does.
func TestMask_HeadersBasicAuth(t *testing.T) {
	ias := Interactions{{
		Request: Request{Headers: http.Header{
			"Authorization": {"Basic dXNlcjpwYXNz"},
		}},
	}}

	ias.Mask()

	want := "Basic " + strings.Repeat("*", len("dXNlcjpwYXNz"))
	if got := ias[0].Request.Headers.Get("Authorization"); got != want {
		t.Errorf("Authorization = %q, want %q", got, want)
	}
}

// TestMask_HeadersAnyScheme covers that an API's own scheme stays visible too, as DeepL's does.
func TestMask_HeadersAnyScheme(t *testing.T) {
	ias := Interactions{{
		Request: Request{Headers: http.Header{
			"Authorization":       {"DeepL-Auth-Key 11111111-2222-3333-4444-555555555555:fx"},
			"Proxy-Authorization": {"no-scheme-here"},
		}},
	}}

	ias.Mask()

	want := "DeepL-Auth-Key " + strings.Repeat("*", len("11111111-2222-3333-4444-555555555555:fx"))
	if got := ias[0].Request.Headers.Get("Authorization"); got != want || !IsMasked(got) {
		t.Errorf("Authorization = %q, want %q, masked", got, want)
	}

	if got := ias[0].Request.Headers.Get("Proxy-Authorization"); got != strings.Repeat("*", len("no-scheme-here")) {
		t.Errorf("Proxy-Authorization = %q", got)
	}
}

func TestMask_Body(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want string
	}{{
		name: "matching key is masked, others are not",
		in:   `{"session":"abcdef0123456789abcdef0123456789","statusCode":200}`,
		want: `{"session":"00000000000000000000000000000000","statusCode":200}`,
	}, {
		name: "a masked number stays a number",
		in:   `{"userId":12345678}`,
		want: `{"userId":0}`,
	}, {
		name: "matching a key redacts the whole subtree",
		in:   `{"credentials":{"user":"me","nested":{"n":7}},"keep":"me"}`,
		want: `{"credentials":{"user":"**","nested":{"n":0}},"keep":"me"}`,
	}, {
		name: "nested and repeated keys are all masked",
		in:   `{"a":{"uuid":"99999999-8888-7777-6666-555555555555"},"b":[{"uuid":"99999999-8888-7777-6666-555555555555"}]}`,
		want: `{"a":{"uuid":"00000000-0000-0000-0000-000000000000"},"b":[{"uuid":"00000000-0000-0000-0000-000000000000"}]}`,
	}, {
		name: "key order is preserved",
		in:   `{"z":1,"m":2,"a":3}`,
		want: `{"z":1,"m":2,"a":3}`,
	}, {
		name: "matching is case-insensitive",
		in:   `{"MAC":"de:ad:be:ef:00:01"}`,
		want: `{"MAC":"00:00:00:00:00:00"}`,
	}, {
		name: "unrelated data is left alone",
		in:   `{"items":[1,2,3],"ok":true,"name":null}`,
		want: `{"items":[1,2,3],"ok":true,"name":null}`,
	}} {
		t.Run(tc.name, func(t *testing.T) {
			ias := Interactions{{
				Response: Response{Body: Body(tc.in)},
			}}

			ias.Mask()

			if got := string(ias[0].Response.Body); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

// TestMask_Values covers identifiers living under keys too generic to redact
// wholesale: masking every "id" would destroy unrelated data, so the value
// itself is listed instead.
func TestMask_Values(t *testing.T) {
	const accountID = "11111111-2222-3333-4444-555555555555"

	ias := Interactions{{
		Response: Response{Body: Body(
			`{"id":"` + accountID + `","ownerId":"` + accountID + `","other":"keep-me","n":5}`,
		)},
	}}

	m := defaultMasker()
	m.Values = []string{accountID}
	ias.maskWith(m)

	want := `{"id":"00000000-0000-0000-0000-000000000000",` +
		`"ownerId":"00000000-0000-0000-0000-000000000000","other":"keep-me","n":5}`
	if got := string(ias[0].Response.Body); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// TestMask_ValuesInPath covers a session an API carries as a segment of its path, which no key names.
func TestMask_ValuesInPath(t *testing.T) {
	const session = "0123456789abcdefghij"

	u, err := url.Parse("https://api.example.com/folder/list.json/" + session + "/0")
	if err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(t.TempDir(), "interactions.json")
	if err := AddInteraction(file, &Interaction{Request: Request{Method: http.MethodGet, URL: *u}}, MaskValues(session)); err != nil {
		t.Fatal(err)
	}

	ias, err := InteractionsReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := ias[0].Request.URL.String(), "https://api.example.com/folder/list.json/********************/0"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// TestMask_ValueInsideLargerString covers an identifier embedded in a longer
// string, such as a user agent or a URL, rather than being the whole value.
func TestMask_ValueInsideLargerString(t *testing.T) {
	ias := Interactions{{
		Response: Response{Body: Body(
			`{"note":"contact someone@personal.test for access"}`,
		)},
	}}

	m := defaultMasker()
	m.Values = []string{"someone@personal.test"}
	ias.maskWith(m)

	want := `{"note":"contact john.doe@example.com for access"}`
	if got := string(ias[0].Response.Body); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// TestMask_InvalidJSONUntouched: masking must never corrupt a recording.
func TestMask_InvalidJSONUntouched(t *testing.T) {
	const body = `<html>not json at all</html>`

	ias := Interactions{{
		Response: Response{Body: Body(body)},
	}}

	ias.Mask()

	if got := string(ias[0].Response.Body); got != body {
		t.Errorf("non-JSON body was altered: %q", got)
	}
}

// TestMask_CSVUntouched: a body that only begins with a JSON value, as a CSV report whose first field is quoted, is
// not JSON, and is kept whole, not cut to that first value.
func TestMask_CSVUntouched(t *testing.T) {
	const body = "\"Symbol\",\"Description\",\"TradeID\"\n\"AA\",\"ALCOA CORP\",\"1592914390\"\n"

	ias := Interactions{{
		Response: Response{Headers: http.Header{"Content-Type": {"text/plain;charset=UTF-8"}}, Body: Body(body)},
	}}

	ias.Mask()
	ias.TrimBodies(MaxStringLen)

	if got := string(ias[0].Response.Body); got != body {
		t.Errorf("CSV body was altered: %q", got)
	}
}

func TestMask_EmptyBody(t *testing.T) {
	ias := Interactions{{Response: Response{}}}

	ias.Mask() // must not panic

	if len(ias[0].Response.Body) != 0 {
		t.Errorf("empty body became %q", ias[0].Response.Body)
	}
}

// TestMask_IDKeys covers keys too generic to redact outright: an account
// identifier under "id" must go, while a structural name under the same key
// must stay.
func TestMask_IDKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want string
	}{{
		name: "a structural name is left alone",
		in:   `{"id":"title"}`,
		want: `{"id":"title"}`,
	}, {
		name: "a UUID is redacted",
		in:   `{"id":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}`,
		want: `{"id":"00000000-0000-0000-0000-000000000000"}`,
	}, {
		name: "a long numeric account id is redacted",
		in:   `{"id":"100200300400500600700"}`,
		want: `{"id":"*********************"}`,
	}, {
		name: "prose of the same length is left alone",
		in:   `{"id":"a rather long descriptive name"}`,
		want: `{"id":"a rather long descriptive name"}`,
	}, {
		name: "a small numeric id keeps its value",
		in:   `{"id":7}`,
		want: `{"id":7}`,
	}} {
		t.Run(tc.name, func(t *testing.T) {
			ias := Interactions{{
				Response: Response{Body: Body(tc.in)},
			}}

			m := defaultMasker()
			m.IDKeys = []string{"id"}
			ias.maskWith(m)

			if got := string(ias[0].Response.Body); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestIsMasked(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"00000000-0000-0000-0000-000000000000", true},
		{"00000000000000000000000000000000", true},
		{"john.doe@example.com", true},
		{"00:00:00:00:00:00", true},
		{"*****", true},
		{"Bearer ******", true},
		{"Basic ******", true},
		{"", false},
		{"title", false},
		{"someone@personal.test", false},
		{"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee", false},
		{"5 * 3 = 15", false},
	} {
		if got := IsMasked(tc.in); got != tc.want {
			t.Errorf("IsMasked(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// TestMask_NameKeys covers replacing a person's name, and the shape check that
// keeps capitalised phrases which are not people intact.
func TestMask_NameKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want string
	}{{
		name: "a person's name is replaced",
		in:   `{"user":"Frieda Muster"}`,
		want: `{"user":"John Doe"}`,
	}, {
		name: "a three-part name is replaced",
		in:   `{"user":"Ada King Lovelace"}`,
		want: `{"user":"John Doe"}`,
	}, {
		name: "a hyphenated name is replaced",
		in:   `{"user":"Marie-Claire Dubois"}`,
		want: `{"user":"John Doe"}`,
	}, {
		name: "a company name is left alone",
		in:   `{"user":"Free Public APIs API"}`,
		want: `{"user":"Free Public APIs API"}`,
	}, {
		name: "a single word is left alone",
		in:   `{"user":"anonymous"}`,
		want: `{"user":"anonymous"}`,
	}, {
		name: "a handle is left alone",
		in:   `{"user":"user_12345"}`,
		want: `{"user":"user_12345"}`,
	}, {
		name: "a name under an unlisted key is left alone",
		in:   `{"breed":"Domestic Shorthair"}`,
		want: `{"breed":"Domestic Shorthair"}`,
	}} {
		t.Run(tc.name, func(t *testing.T) {
			ias := Interactions{{
				Response: Response{Body: Body(tc.in)},
			}}

			m := defaultMasker()
			m.NameKeys = []string{"user"}
			ias.maskWith(m)

			if got := string(ias[0].Response.Body); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestRedactsBodyKey(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{"userId", true},
		{"USERID", true}, // case-insensitive
		{"session", true},
		{"password", true},
		{"id", false}, // too generic for the default masker
		{"count", false},
		{"", false},
	} {
		if got := RedactsBodyKey(tc.in); got != tc.want {
			t.Errorf("RedactsBodyKey(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// TestMask_UsernameKeys covers replacing a handle while keeping its case, so
// that an API storing the same handle several ways still looks consistent.
func TestMask_UsernameKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want string
	}{{
		name: "lower case stays lower case",
		in:   `{"username":"frieda"}`,
		want: `{"username":"johndoe"}`,
	}, {
		name: "capitalised stays capitalised",
		in:   `{"username":"FriedaMuster"}`,
		want: `{"username":"JohnDoe"}`,
	}, {
		name: "upper case stays upper case",
		in:   `{"username":"FRIEDA"}`,
		want: `{"username":"JOHNDOE"}`,
	}, {
		name: "a leading @ is kept",
		in:   `{"username":"@frieda"}`,
		want: `{"username":"@johndoe"}`,
	}, {
		name: "a leading @ with capitals is kept",
		in:   `{"username":"@FriedaMuster"}`,
		want: `{"username":"@JohnDoe"}`,
	}, {
		name: "both spellings of one handle stay consistent",
		in:   `{"username":"FriedaMuster","lowerCaseUsername":"friedamuster"}`,
		want: `{"username":"JohnDoe","lowerCaseUsername":"johndoe"}`,
	}, {
		name: "an empty handle is left alone",
		in:   `{"username":""}`,
		want: `{"username":""}`,
	}, {
		name: "an unlisted key is left alone",
		in:   `{"nickname":"frieda"}`,
		want: `{"nickname":"frieda"}`,
	}} {
		t.Run(tc.name, func(t *testing.T) {
			ias := Interactions{{
				Response: Response{Body: Body(tc.in)},
			}}

			m := defaultMasker()
			m.UsernameKeys = []string{"username", "lowerCaseUsername"}
			ias.maskWith(m)

			if got := string(ias[0].Response.Body); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

func TestIsMasked_Personas(t *testing.T) {
	for _, s := range []string{
		"john.doe@example.com", "John Doe",
		"johndoe", "JohnDoe", "JOHNDOE", "@johndoe", "@JohnDoe",
	} {
		if !IsMasked(s) {
			t.Errorf("IsMasked(%q) = false, want true", s)
		}
	}

	for _, s := range []string{"john", "doe", "John Doe Smith Jones Brown"} {
		if IsMasked(s) {
			t.Errorf("IsMasked(%q) = true, want false", s)
		}
	}
}

func TestMask_RdToken(t *testing.T) {
	// X-Rd-Token is an API token. The non-canonical spelling is deliberate:
	// the masker lowercases both sides, so it matches regardless of case.
	ias := Interactions{{
		Request: Request{Headers: http.Header{
			"X-RD-Token": {"rd_live_9f8e7d6c5b4a3210"},
			"Accept":     {"application/json"},
		}},
	}}

	ias.Mask()

	got := ias[0].Request.Headers["X-RD-Token"][0] //nolint:staticcheck
	if got == "rd_live_9f8e7d6c5b4a3210" {
		t.Fatal("X-Rd-Token was not masked")
	}

	if !IsMasked(got) {
		t.Errorf("X-Rd-Token = %q, want a masked value", got)
	}

	if got := ias[0].Request.Headers.Get("Accept"); got != "application/json" {
		t.Errorf("Accept should be untouched, got %q", got)
	}
}

// TestInteraction_Mask redacts, in one interaction, the defaults and what the options name, and leaves the rest.
func TestInteraction_Mask(t *testing.T) {
	t.Parallel()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/quote?symbol=F&token=k3y", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set("Authorization", "Bearer k3y")
	req.Header.Set("X-Finnhub-Token", "k3y")
	req.Header.Set("Accept", "application/json")

	rec, err := NewRequest(req)
	if err != nil {
		t.Fatal(err)
	}

	ia := &Interaction{Request: rec}
	ia.Mask(MaskHeaders("X-Finnhub-Token"))

	for _, h := range []string{"Authorization", "X-Finnhub-Token"} {
		if got := ia.Request.Headers.Get(h); strings.Contains(got, "k3y") {
			t.Errorf("%s is %q, want it masked", h, got)
		}
	}

	if got := ia.Request.Headers.Get("Accept"); got != "application/json" {
		t.Errorf("Accept is %q, want it kept", got)
	}

	if got := ia.Request.URL.RawQuery; strings.Contains(got, "k3y") || !strings.Contains(got, "symbol=F") {
		t.Errorf("query is %q, want token masked and symbol kept", got)
	}
}

// TestMask_CredentialHeaders masks by default a header whose name ends in a word that says it carries a credential,
// whatever the API calls it, and leaves others, and a query parameter such a word ends, as a page_token, alone.
func TestMask_CredentialHeaders(t *testing.T) {
	t.Parallel()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://example.com/list?page_token=next", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}

	for _, h := range []string{"X-Finnhub-Token", "X-Goog-Api-Key", "X-Shopify-Access-Token", "X-Hub-Signature", "X-Client", "Accept"} {
		req.Header.Set(h, "s3cr3t")
	}

	rec, err := NewRequest(req)
	if err != nil {
		t.Fatal(err)
	}

	ias := Interactions{{Request: rec}}
	ias.Mask()

	for h, masked := range map[string]bool{
		"X-Finnhub-Token": true, "X-Goog-Api-Key": true, "X-Shopify-Access-Token": true, "X-Hub-Signature": true,
		"X-Client": false, "Accept": false,
	} {
		if got := ias[0].Request.Headers.Get(h); (got != "s3cr3t") != masked {
			t.Errorf("%s is %q, want it masked: %v", h, got, masked)
		}
	}

	if got := ias[0].Request.URL.RawQuery; got != "page_token=next" {
		t.Errorf("query is %q, want a cursor kept", got)
	}
}

// An API may answer with the caller's own credentials, as Habitica does with the user a spell is cast by.
func TestMask_CredentialsInAnswer(t *testing.T) {
	t.Parallel()

	ia := &Interaction{Response: Response{Body: Body(
		`{"user":{"apiToken":"b1946ac9-2492-4d23-8f2a-7c1f5d0e6a11","auth_token":"s3cr3t","pushDevices":[{"regId":"cEV:APA91b","type":"android"}]}}`,
	)}}
	ia.Mask()

	want := `{"user":{"apiToken":"00000000-0000-0000-0000-000000000000","auth_token":"******","pushDevices":[{"regId":"**********","type":"android"}]}}`
	if got := string(ia.Response.Body); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
