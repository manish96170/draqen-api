package s3compat

import (
	"testing"

	"github.com/manish96170/draqen-api/internal/platform/ports"
)

func TestEndpointValidation(t *testing.T) {
	bad := []Config{
		{Endpoint: "http://minio.example:9000"},
		{Endpoint: "ftp://h.example"},
		{Endpoint: "https://user:pw@h.example"},
		{Endpoint: "https://h.example/path"},
		{Endpoint: "https://h.example/?q=1"},
		{Endpoint: "https://169.254.169.254"},
		{Endpoint: "https://[fe80::1]"},
		{Endpoint: "https://[fd00:ec2::254]"},
		{Endpoint: "https://[::ffff:169.254.169.254]"},
		{Endpoint: "https://metadata.google.internal"},
		{Endpoint: "https://100.100.100.200", AllowHTTP: true},
		{Endpoint: "https://h.example", Profile: "nope"},
		{Profile: ProfileMinIO},
		{Endpoint: "https://h.example", Region: "US East"},
	}
	for _, c := range bad {
		if _, err := Resolve(c); ports.KindOf(err) != ports.KindInvalid {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if _, err := Resolve(Config{Endpoint: "http://localhost:9000", AllowHTTP: true}); err != nil {
		t.Errorf("dev http: %v", err)
	}
	if _, err := Resolve(Config{Endpoint: "http://169.254.169.254", AllowHTTP: true, AllowLinkLocal: true}); err != nil {
		t.Errorf("explicit link-local: %v", err)
	}
}

func TestProfilesAndRegions(t *testing.T) {
	cases := []struct {
		c    Config
		want Endpoint
	}{
		{Config{Region: "eu-west-1"}, Endpoint{ProfileAWS, "", "eu-west-1", false}},
		{Config{Region: "eu-west-1", PathStyle: true}, Endpoint{ProfileAWS, "", "eu-west-1", true}},
		{Config{Endpoint: "https://s3.eu-west-1.amazonaws.com", Region: "eu-west-1"}, Endpoint{ProfileAWS, "https://s3.eu-west-1.amazonaws.com", "eu-west-1", false}},
		{Config{Endpoint: "https://acc.r2.cloudflarestorage.com"}, Endpoint{ProfileR2, "https://acc.r2.cloudflarestorage.com", "auto", true}},
		{Config{Profile: ProfileGCS}, Endpoint{ProfileGCS, "https://storage.googleapis.com", "auto", false}},
		{Config{Profile: ProfileOCI, Namespace: "ns1", Region: "us-ashburn-1"},
			Endpoint{ProfileOCI, "https://ns1.compat.objectstorage.us-ashburn-1.oci.customer-oci.com", "us-ashburn-1", true}},
		{Config{Endpoint: "https://ns1.compat.objectstorage.uk-london-1.oci.customer-oci.com", Region: "uk-london-1"},
			Endpoint{ProfileOCI, "https://ns1.compat.objectstorage.uk-london-1.oci.customer-oci.com", "uk-london-1", true}},
		{Config{Endpoint: "https://minio.example:9000"}, Endpoint{ProfileGeneric, "https://minio.example:9000", "us-east-1", true}},
	}
	for _, c := range cases {
		got, err := Resolve(c.c)
		if err != nil || got != c.want {
			t.Errorf("%+v: got %+v %v, want %+v", c.c, got, err, c.want)
		}
	}
	for _, c := range []Config{{}, {Profile: ProfileOCI, Region: "us-ashburn-1"}} {
		if _, err := Resolve(c); err == nil {
			t.Errorf("%+v: want error", c)
		}
	}
}
