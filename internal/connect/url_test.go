package connect

import (
	"net/url"
	"testing"
)

func TestSplitURL(t *testing.T) {
	tests := []struct {
		in   string
		want Parts
		out  string // URL() afterwards
	}{
		{"postgres://app:s3cret@db.internal:6432/shop?sslmode=verify-full",
			Parts{Host: "db.internal", Port: "6432", User: "app", Password: "s3cret", Database: "shop", Params: url.Values{"sslmode": {"verify-full"}}},
			"postgres://app@db.internal:6432/shop?sslmode=verify-full"},
		{"postgresql://localhost", Parts{Host: "localhost", Params: url.Values{}}, "postgres://localhost"},
		{"postgres://me@[::1]:5432/x", Parts{Host: "::1", Port: "5432", User: "me", Database: "x", Params: url.Values{}}, "postgres://me@[::1]:5432/x"},
		{"postgres://a%40b:p%2Fw@h/d", Parts{Host: "h", User: "a@b", Password: "p/w", Database: "d", Params: url.Values{}}, "postgres://a%40b@h/d"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := SplitURL(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if got.Host != tt.want.Host || got.Port != tt.want.Port || got.User != tt.want.User ||
				got.Password != tt.want.Password || got.Database != tt.want.Database || got.Params.Encode() != tt.want.Params.Encode() {
				t.Errorf("got %+v\nwant %+v", got, tt.want)
			}
			if u := got.URL(); u != tt.out {
				t.Errorf("URL() = %q, want %q", u, tt.out)
			}
		})
	}
	if _, err := SplitURL("host=x dbname=y"); err == nil {
		t.Error("key=value is not a URL")
	}
}
