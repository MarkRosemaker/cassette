package cassette_test

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MarkRosemaker/cassette"
)

// A credential is masked wherever a call carries it before the call is written, and the call still replays: the
// credential a client sends matches what the recording has in its place.
func TestAddInteraction_WritesNoCredential(t *testing.T) {
	t.Parallel()

	const (
		secret = "s3cr3t"
		form   = "application/x-www-form-urlencoded"
		js     = "application/json"
	)

	for _, tc := range []struct {
		name, url, contentType, body string
		answerType, answer           string
		opts                         []cassette.MaskOption
		want                         string // what the file still says
	}{
		{
			name: "a form", url: "https://a.example/token", contentType: form,
			body: "client_secret=" + secret + "&grant_type=password&password=" + secret + "&username=me%40home.test",
			want: "client_secret=******&grant_type=password&password=******&username=john.doe%40example.com",
		},
		{
			name: "a form field an option names", url: "https://a.example/", contentType: form + "; charset=utf-8", body: "code=" + secret,
			opts: []cassette.MaskOption{cassette.MaskKeys("code")}, want: "code=******",
		},
		{
			name: "a password in the URL", url: "https://me:" + secret + "@a.example/", contentType: js, body: `{}`,
			want: "https://me:",
		},
		{
			name: "an ID token", url: "https://a.example/", contentType: js, body: `{}`,
			answerType: js, answer: `{"id_token":"` + secret + `"}`, want: `"id_token": "******"`,
		},
		{
			name: "a value given, in XML and the query", url: "https://a.example/?sid=" + secret, contentType: js, body: `{}`,
			answerType: "text/xml", answer: "<session>" + secret + "</session>",
			opts: []cassette.MaskOption{cassette.MaskValues(secret)}, want: "sid=******",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := cassette.Replay(nil, cassette.RecordMisses(roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {tc.answerType}, "X-Session": {tc.answer}},
					Body:       io.NopCloser(strings.NewReader(tc.answer)),
				}, nil
			})))

			headers := func() http.Header { return http.Header{"Content-Type": {tc.contentType}} }
			if _, err := call(t, rec, http.MethodPost, tc.url, tc.body, headers()); err != nil {
				t.Fatal(err)
			}

			ia := rec.Interactions()[0]
			if tc.opts == nil {
				ia.Response.Headers.Del("X-Session") // only a value given is masked in a header of any name
			}

			path := filepath.Join(t.TempDir(), "interactions.json")
			if err := cassette.AddInteraction(path, ia, tc.opts...); err != nil {
				t.Fatal(err)
			}

			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			if strings.Contains(string(b), secret) || strings.Contains(string(b), "home.test") {
				t.Errorf("the credential is written:\n%s", b)
			}

			if !strings.Contains(string(b), tc.want) {
				t.Errorf("want %s in:\n%s", tc.want, b)
			}

			ias, err := cassette.InteractionsReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := call(t, cassette.Replay(ias), http.MethodPost, tc.url, tc.body, headers()); err != nil {
				t.Errorf("the masked recording does not replay: %v", err)
			}
		})
	}
}

// Only what is masked matches anything: another field, or another value of one, is another call.
func TestReplay_FormDiffers(t *testing.T) {
	t.Parallel()

	form := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}

	ia := recorded(t, http.MethodPost, "https://a.example/token", "grant_type=password&password=******", http.StatusOK, `"ok"`)
	ia.Request.Headers = form

	for _, body := range []string{"grant_type=refresh&password=x", "grant_type=password&secret=x", "grant_type=password"} {
		if _, err := call(t, cassette.Replay(cassette.Interactions{ia}), http.MethodPost, "https://a.example/token", body, form.Clone()); err == nil {
			t.Errorf("%s is answered by a recording of another call", body)
		}
	}
}

// A page in another encoding than UTF-8, which JSON cannot hold, is recorded all the same, and once.
func TestAddInteraction_NotUTF8(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "interactions.json")

	for range 2 {
		ia := recorded(t, http.MethodGet, "https://a.example/", "", http.StatusOK, "caf\xe9")
		ia.Response.Headers = http.Header{"Content-Type": {"text/html; charset=ISO-8859-1"}}

		if err := cassette.AddInteraction(path, ia); err != nil {
			t.Fatal(err)
		}
	}

	ias, err := cassette.InteractionsReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if len(ias) != 1 || string(ias[0].Response.Body) != "caf\uFFFD" {
		t.Errorf("got %d calls, the first answered with %q", len(ias), ias[0].Response.Body)
	}
}

// A transport may leave out the body, as http.Client allows.
func TestNewResponse_NilBody(t *testing.T) {
	t.Parallel()

	r, err := cassette.NewResponse(&http.Response{StatusCode: http.StatusNoContent})
	if err != nil || r.StatusCode != http.StatusNoContent || r.BodyOmitted {
		t.Errorf("got %+v, %v", r, err)
	}
}
