package main

import "testing"

func TestEnvBool(t *testing.T) {
	cases := []struct {
		value string
		want  bool
	}{
		{"1", true},
		{"true", true},
		{"TRUE", true},
		{"yes", true},
		{"on", true},
		{" On ", true},
		{"0", false},
		{"false", false},
		{"no", false},
		{"off", false},
		{"", false},
		{"random", false},
	}
	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("YTD_TEST_BOOL", tc.value)
			if got := envBool("YTD_TEST_BOOL"); got != tc.want {
				t.Errorf("envBool(%q) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
	if got := envBool("YTD_TEST_BOOL_UNSET_12345"); got != false {
		t.Errorf("unset envBool = %v, want false", got)
	}
}
