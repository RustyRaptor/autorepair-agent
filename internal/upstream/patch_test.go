package upstream

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const goodPatch = "diff --git a/src/yt/solver/solvers.ts b/src/yt/solver/solvers.ts\nindex 1..2 100644\n--- a/src/yt/solver/solvers.ts\n+++ b/src/yt/solver/solvers.ts\n@@ -1 +1 @@\n-old\n+new\n"

func TestValidatePatchSurfaceAcceptsOnlyAllowedPaths(t *testing.T) {
	allowed := []string{"src/yt/solver/solvers.ts"}
	if err := ValidatePatchSurface(goodPatch, allowed); err != nil {
		t.Fatal(err)
	}
	for name, patch := range map[string]string{
		"other file":    "diff --git a/package.json b/package.json\n",
		"new file mode": goodPatch + "new file mode 100644\n",
		"rename":        goodPatch + "rename from x\n",
		"binary":        goodPatch + "GIT binary patch\n",
		"empty":         "",
		"not a diff":    "just some text",
	} {
		if err := ValidatePatchSurface(patch, allowed); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

func TestDiffFetchesThePRPatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/pulls/80") || r.Header.Get("Accept") != "application/vnd.github.v3.diff" {
			t.Errorf("unexpected request %s %s", r.URL.Path, r.Header.Get("Accept"))
		}
		_, _ = w.Write([]byte(goodPatch))
	}))
	defer srv.Close()
	g := &GitHub{BaseURL: srv.URL, Client: srv.Client()}
	got, err := g.Diff(context.Background(), "yt-dlp", "ejs", 80)
	if err != nil || got != goodPatch {
		t.Fatalf("diff %q err %v", got, err)
	}
}

func TestDiffFailsOnNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()
	g := &GitHub{BaseURL: srv.URL, Client: srv.Client()}
	if _, err := g.Diff(context.Background(), "yt-dlp", "ejs", 1); err == nil {
		t.Fatal("404 accepted")
	}
}
