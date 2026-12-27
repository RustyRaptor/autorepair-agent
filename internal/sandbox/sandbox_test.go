package sandbox

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestArgsEnforceTheIsolationContract(t *testing.T) {
	args, err := Args(Spec{Name: "s", Image: "img", Workspace: "/w", SocketDir: "/sock", ReadOnlyDir: "/assets", Command: []string{"pi", "--print"}})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--network=none", "--read-only", "--cap-drop=all", "--security-opt=no-new-privileges", "--userns=keep-id", "-v /w:/work:rw,Z", "-v /sock:/broker:rw,Z", "-v /assets:/agent:ro,z", "img pi --print"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %s", want, joined)
		}
	}
	for _, bad := range []string{"--network=host", "--privileged", "--cap-add", "-v /:/"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("forbidden %q in %s", bad, joined)
		}
	}
}

func TestArgsDefaultsAndValidation(t *testing.T) {
	if _, err := Args(Spec{}); err == nil {
		t.Fatal("empty spec accepted")
	}
	args, err := Args(Spec{Name: "s", Image: "img", Workspace: "/w", Command: []string{"sh"}})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--memory 1024m") || !strings.Contains(joined, "--cpus 1") {
		t.Fatalf("defaults missing: %s", joined)
	}
	if strings.Contains(joined, "/broker") {
		t.Fatal("no socket dir must mean no socket mount")
	}
}

func TestRunWrapsFailure(t *testing.T) {
	ok := func(context.Context, string, string, ...string) ([]byte, error) { return []byte("done"), nil }
	if out, err := Run(context.Background(), ok, Spec{Name: "s", Image: "img", Workspace: "/w", Command: []string{"sh"}}); err != nil || string(out) != "done" {
		t.Fatalf("out %q err %v", out, err)
	}
	bad := func(context.Context, string, string, ...string) ([]byte, error) { return nil, errors.New("boom") }
	if _, err := Run(context.Background(), bad, Spec{Name: "s", Image: "img", Workspace: "/w", Command: []string{"sh"}}); err == nil {
		t.Fatal("failure hidden")
	}
}

func TestSafeEnvRefusesCredentialNames(t *testing.T) {
	if !SafeEnv([]string{"HOME=/tmp", "LANG=C"}) {
		t.Fatal("harmless env refused")
	}
	for _, bad := range []string{"API_KEY=1", "GH_TOKEN=1", "MY_SECRET=1", "DB_PASSWORD=1"} {
		if SafeEnv([]string{bad}) {
			t.Fatalf("credential env accepted: %s", bad)
		}
	}
}
