package dotenv

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(p, []byte(`# comment
WEAVE_T_A="quoted value"
export WEAVE_T_B=plain # trailing comment
WEAVE_T_C='single'
WEAVE_T_KEEP=from-file
not a pair
`), 0o644)
	t.Setenv("WEAVE_T_KEEP", "from-env")
	for _, k := range []string{"WEAVE_T_A", "WEAVE_T_B", "WEAVE_T_C"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}

	if err := Load(p); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"WEAVE_T_A": "quoted value", "WEAVE_T_B": "plain", "WEAVE_T_C": "single", "WEAVE_T_KEEP": "from-env",
	} {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if err := Load(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatalf("missing file: %v", err)
	}
}
