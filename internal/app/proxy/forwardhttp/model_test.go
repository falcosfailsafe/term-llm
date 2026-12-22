package forwardhttp

import "testing"

func TestSetJSONModel(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"replaces", `{"state":1.0, "model" : "jev-latest" ,"questions":{"model":"kept"}}`, `{"state":1.0, "model" : "jev-1.16.0" ,"questions":{"model":"kept"}}`},
		{"adds when omitted", "{\n \"state\":\"a\\u0062\"}\n", "{\"model\":\"jev-1.16.0\",\n \"state\":\"a\\u0062\"}\n"},
		{"adds to empty object", `{ }`, `{"model":"jev-1.16.0" }`},
		{"replaces null", `{"model":null}`, `{"model":"jev-1.16.0"}`},
		{"replaces escaped name", `{"mod\u0065l":"x"}`, `{"mod\u0065l":"jev-1.16.0"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SetJSONModel([]byte(tc.in), "jev-1.16.0")
			if err != nil || string(got) != tc.want {
				t.Fatalf("got %s (%v), want %s", got, err, tc.want)
			}
		})
	}
	for _, in := range []string{``, `[]`, `"x"`, `{"model":"a"`, `{"model":"a","model":"b"}`, `{} {}`, `{"a":}`} {
		if got, err := SetJSONModel([]byte(in), "m"); err == nil {
			t.Errorf("accepted %q as %s", in, got)
		}
	}
}
