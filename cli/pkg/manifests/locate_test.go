package manifests

import "testing"

func TestDeletionNamespace(t *testing.T) {
	const failure = "error"
	for _, tc := range []struct {
		name                   string
		found                  []string
		last, expected, forced string
		known                  bool
		want                   string
	}{
		{name: "runs where it was deployed", found: []string{"blog"}, last: "blog", known: true, want: "blog"},
		{name: "prefers the last deployment", found: []string{"a", "b"}, last: "b", known: true, want: "b"},
		{name: "only leftovers", last: "blog", known: true, want: "blog"},
		{name: "never deployed", known: true, want: ""},
		{name: "never deployed, a namesake runs", found: []string{"theirs"}, known: true, want: failure},
		{name: "never deployed, with paas.yaml", expected: "blog", known: true, want: ""},
		{name: "unknown", want: failure},
		{name: "deployed from another machine, by name", found: []string{"team"}, want: failure},
		{name: "deployed from another machine, with paas.yaml", found: []string{"team"}, expected: "team", want: "team"},
		{name: "paas.yaml names another namespace", found: []string{"theirs"}, expected: "mine", want: failure},
		{name: "someone else's app", found: []string{"theirs"}, last: "mine", known: true, want: failure},
		{name: "chosen", found: []string{"a", "b"}, last: "a", forced: "b", known: true, want: "b"},
		{name: "chosen but absent", found: []string{"a"}, last: "a", forced: "typo", known: true, want: failure},
		{name: "chosen leftovers", found: []string{"theirs"}, last: "mine", forced: "mine", known: true, want: "mine"},
	} {
		got, err := deletionNamespace("blog", tc.found, tc.last, tc.expected, tc.forced, tc.known)
		if err != nil {
			got = failure
		}
		if got != tc.want {
			t.Errorf("%s: got %q, %v, want %q", tc.name, got, err, tc.want)
		}
	}
}
