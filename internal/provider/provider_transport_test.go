package provider

import (
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

func TestTransportOptionsFromConfig(t *testing.T) {
	config := GraylogProviderModel{
		CACertificate:      types.StringValue("PEM"),
		InsecureSkipVerify: types.BoolValue(true),
		Timeout:            types.Int64Value(90),
	}
	t.Setenv("GRAYLOG_CA_CERTIFICATE", "ENV")
	t.Setenv("GRAYLOG_INSECURE_SKIP_VERIFY", "false")
	t.Setenv("GRAYLOG_TIMEOUT", "5")

	opts, diags := transportOptions(config)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if opts.CACertificatePEM != "PEM" || !opts.InsecureSkipVerify || opts.Timeout != 90*time.Second {
		t.Errorf("config should win over env, got %+v", opts)
	}
}

func TestTransportOptionsFromEnv(t *testing.T) {
	config := GraylogProviderModel{
		CACertificate:      types.StringNull(),
		InsecureSkipVerify: types.BoolNull(),
		Timeout:            types.Int64Null(),
	}
	t.Setenv("GRAYLOG_CA_CERTIFICATE", "ENV")
	t.Setenv("GRAYLOG_INSECURE_SKIP_VERIFY", "true")
	t.Setenv("GRAYLOG_TIMEOUT", "5")

	opts, diags := transportOptions(config)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if opts.CACertificatePEM != "ENV" || !opts.InsecureSkipVerify || opts.Timeout != 5*time.Second {
		t.Errorf("env fallback not applied, got %+v", opts)
	}
}

func TestTransportOptionsDefaults(t *testing.T) {
	config := GraylogProviderModel{
		CACertificate:      types.StringNull(),
		InsecureSkipVerify: types.BoolNull(),
		Timeout:            types.Int64Null(),
	}
	t.Setenv("GRAYLOG_CA_CERTIFICATE", "")
	t.Setenv("GRAYLOG_INSECURE_SKIP_VERIFY", "")
	t.Setenv("GRAYLOG_TIMEOUT", "")

	opts, diags := transportOptions(config)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if opts != (client.TransportOptions{}) {
		t.Errorf("want zero options, got %+v", opts)
	}
}

func TestTransportOptionsInvalidEnv(t *testing.T) {
	config := GraylogProviderModel{
		CACertificate:      types.StringNull(),
		InsecureSkipVerify: types.BoolNull(),
		Timeout:            types.Int64Null(),
	}
	for _, tc := range []struct{ env, value string }{
		{"GRAYLOG_INSECURE_SKIP_VERIFY", "yes please"},
		{"GRAYLOG_TIMEOUT", "30s"},
		{"GRAYLOG_TIMEOUT", "0"},
	} {
		t.Run(tc.env+"="+tc.value, func(t *testing.T) {
			t.Setenv("GRAYLOG_INSECURE_SKIP_VERIFY", "")
			t.Setenv("GRAYLOG_TIMEOUT", "")
			t.Setenv(tc.env, tc.value)
			if _, diags := transportOptions(config); !diags.HasError() {
				t.Errorf("want an error for %s=%q", tc.env, tc.value)
			}
		})
	}
}

func TestUserAgent(t *testing.T) {
	cases := []struct{ tf, provider, want string }{
		{"1.12.5", "0.1.8", "Terraform/1.12.5 terraform-provider-graylog/0.1.8"},
		{"", "0.1.8", "terraform-provider-graylog/0.1.8"},
		{"1.12.5", "", "Terraform/1.12.5 terraform-provider-graylog"},
		{"", "", "terraform-provider-graylog"},
	}
	for _, tc := range cases {
		if got := userAgent(tc.tf, tc.provider); got != tc.want {
			t.Errorf("userAgent(%q, %q) = %q, want %q", tc.tf, tc.provider, got, tc.want)
		}
	}
}
