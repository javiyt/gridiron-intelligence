// Fuzz targets for URL canonicalization used for duplicate detection
// (ticket #35). canonicalURL is unexported, so these targets live in the
// matching package's own test binary.
//
//	go test ./internal/matching -run '^$' -fuzz FuzzCanonicalURL -fuzztime 20s
package matching

import (
	"net/url"
	"strings"
	"testing"
)

const t35MaxFuzzInput = 2048

// FuzzCanonicalURL asserts the documented canonicalization contract on
// arbitrary input: no panic, no fragment, no utm_* parameter, lowercase
// host, and a canonical form that is stable under re-canonicalization.
func FuzzCanonicalURL(f *testing.F) {
	for _, seed := range []string{
		"",
		"not a url",
		"/relative/path",
		"https://example.com/nfl/dolphins-sign-john-smith",
		"https://EXAMPLE.com/a?utm_source=newsletter&utm_medium=email&id=7",
		"https://example.com/a#section-2",
		"https://example.com/a?b=2&a=1",
		"https://example.com/a?UTM_Campaign=x&keep=1",
		"https://example.com:8080/a?q=",
		"https://example.com/a?q=hello world",
		"https://user:pass@example.com/a",
		"https://[::1]/a",
		"http://",
		"https://",
		"://",
		"%",
		"https://example.com/%zz",
		"\xff\xfe",
		strings.Repeat("a", t35MaxFuzzInput),
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > t35MaxFuzzInput {
			t.Skipf("input %d bytes exceeds the %d byte fuzz bound", len(s), t35MaxFuzzInput)
		}
		got := canonicalURL(s)
		if got == "" {
			return // unparseable or host-less input is dropped by contract
		}
		u, err := url.Parse(got)
		if err != nil {
			t.Fatalf("canonicalURL returned unparseable %q for %q: %v", got, s, err)
		}
		if u.Host == "" {
			t.Fatalf("canonicalURL returned a host-less URL %q for %q", got, s)
		}
		if u.Fragment != "" {
			t.Fatalf("canonicalURL kept fragment %q for %q", u.Fragment, s)
		}
		if u.Host != strings.ToLower(u.Host) {
			t.Fatalf("canonicalURL kept a non-lowercase host %q for %q", u.Host, s)
		}
		for k := range u.Query() {
			if strings.HasPrefix(strings.ToLower(k), "utm_") {
				t.Fatalf("canonicalURL kept tracking parameter %q for %q", k, s)
			}
		}
		if again := canonicalURL(got); again != got {
			t.Fatalf("canonicalURL not idempotent: %q -> %q -> %q", s, got, again)
		}
	})
}

// FuzzCanonicalURLDuplicateDetection asserts the actual promise the function
// exists for: a URL that differs from itself only by fragment or by utm_*
// tracking parameters canonicalizes to the same duplicate-detection key.
// The variants are derived from the fuzzed base rather than fuzzed
// independently, so the only difference between the two inputs is always
// the one under test.
func FuzzCanonicalURLDuplicateDetection(f *testing.F) {
	f.Add("https://example.com/a?x=1")
	f.Add("https://example.com/a")
	f.Add("https://example.com/a?")
	f.Add("https://EXAMPLE.com/A?UTM_Campaign=x")
	f.Add("https://example.com/a?utm_source=n")
	f.Add("https://example.com/a#top")
	f.Add("//host/a")
	f.Fuzz(func(t *testing.T, base string) {
		if len(base) > t35MaxFuzzInput {
			t.Skip("input exceeds the fuzz bound")
		}
		want := canonicalURL(base)
		if want == "" {
			return
		}
		// A fragment must never defeat duplicate detection.
		if got := canonicalURL(base + "#section-9"); got != want {
			t.Fatalf("fragment defeated duplicate detection for %q: %q vs %q", base, want, got)
		}
		// Nor may utm_* tracking parameters.
		sep := "?"
		if strings.Contains(base, "?") {
			sep = "&"
		}
		tracked := base + sep + "utm_source=newsletter"
		if got := canonicalURL(tracked); got != want {
			t.Fatalf("utm_* tracking defeated duplicate detection for %q: %q vs %q (tracked %q -> %q)", base, want, got, tracked, got)
		}
	})
}
