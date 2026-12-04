package commands

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/canonical/inference/internal/snapcatalog"
	"github.com/canonical/inference/internal/snapd"
	"github.com/mattn/go-runewidth"
)

func TestFindFiltersStoreResults(t *testing.T) {
	ctx, stdout, stderr := newTestContext()
	ctx.SnapCatalog = snapcatalog.WriteFakeCatalog(t, `[
		{"snap":"qwen3"},
		{"snap":"aaa-related"},
		{"snap":"gemma4","engines":[{"name":"nvidia-gpu"},{"name":"cpu"}],
		 "models":[{"name":"small","capabilities":["text"]},{"name":"large","capabilities":["vision","text"]}]}
	]`)
	socket := filepath.Join(t.TempDir(), "snapd.socket")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v2/find" || request.URL.Query().Get("q") != "Gemma 4" {
			t.Errorf("unexpected request %s, want path %q with q=%q", request.URL, "/v2/find", "Gemma 4")
		}
		if _, err := fmt.Fprint(w, `{"type":"sync","result":[{"name":"box-linux"},{"name":"aaa-related","title":"Gemma 4"},{"name":"gemma4"},{"name":"gemma4"}]}`); err != nil {
			t.Errorf("writing find response: %v", err)
		}
	}))
	if err := server.Listener.Close(); err != nil {
		t.Fatal(err)
	}
	server.Listener = listener
	server.Start()
	t.Cleanup(server.Close)
	ctx.SnapdClient = &snapd.Client{Socket: socket}

	want := fmt.Sprintf("%-13s%s\n", "PROVIDER", "CAPABILITIES") +
		fmt.Sprintf("%-13s%s\n", "gemma4", "text, vision") +
		fmt.Sprintf("%-13s%s\n", "aaa-related", "-")
	for _, args := range [][]string{{"Gemma 4"}, {"Gemma", "4"}} {
		stdout.Reset()
		stderr.Reset()
		if err := execute(Find(ctx), args...); err != nil {
			t.Fatal(err)
		}
		if got := stdout.String(); got != want {
			t.Fatalf("args %q: got:\n%q\nwant:\n%q", args, got, want)
		}
		wantStderr := "\n" + `Hint: Run "inference info <provider>" for details.` + "\n"
		if got := stderr.String(); got != wantStderr {
			t.Fatalf("unexpected stderr: want %q, got %q", wantStderr, got)
		}
	}
}

func TestFindRanking(t *testing.T) {
	for _, test := range []struct {
		name    string
		query   string
		results []snapd.FindResult
		want    string
	}{
		{
			name: "name before description", query: "qwen",
			results: []snapd.FindResult{{Name: "mimo-v2-6", Description: "Distilled from Qwen"}, {Name: "qwen3"}},
			want:    "qwen3,mimo-v2-6",
		},
		{
			name: "field priority", query: " GeMmA ",
			results: []snapd.FindResult{
				{Name: "unmatched"},
				{Name: "description", Description: "Gemma model"},
				{Name: "summary", Summary: "Gemma model"},
				{Name: "title", Title: "Gemma model"},
				{Name: "gemma4"},
			},
			want: "gemma4,title,summary,description,unmatched",
		},
		{
			name: "more matching words first", query: "gemma 4",
			results: []snapd.FindResult{{Name: "gemma3"}, {Name: "gemma4"}},
			want:    "gemma4,gemma3",
		},
		{
			name: "lower fields break ties", query: "qwen",
			results: []snapd.FindResult{{Name: "qwen3"}, {Name: "qwen-vl", Title: "Qwen vision"}},
			want:    "qwen-vl,qwen3",
		},
		{
			name: "ties preserve store order", query: "qwen",
			results: []snapd.FindResult{{Name: "qwen3-8"}, {Name: "qwen3-5"}},
			want:    "qwen3-8,qwen3-5",
		},
		{
			name: "repeated query words count once", query: "gemma GEMMA 4",
			results: []snapd.FindResult{{Name: "4", Title: "Gemma"}, {Name: "gemma"}},
			want:    "4,gemma",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			rankFindResults(test.results, test.query)
			var names []string
			for _, result := range test.results {
				names = append(names, result.Name)
			}
			if got := strings.Join(names, ","); got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestFindTableMissingMetadata(t *testing.T) {
	for _, models := range [][]snapcatalog.Model{nil, {{Name: "embedding", Capabilities: nil}}} {
		cmd := &findCommand{}
		got, err := cmd.outputTable(buildFindResults([]snapcatalog.Entry{{SnapName: "gemma4", Models: models}}))
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("%-10s%s\n", "PROVIDER", "CAPABILITIES") +
			fmt.Sprintf("%-10s%s\n", "gemma4", "-")
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

func Example_findCommand_outputJSON() {
	cmd := findCommand{}
	results := buildFindResults([]snapcatalog.Entry{
		{SnapName: "gemma4", Models: []snapcatalog.Model{
			{Capabilities: []string{"vision", "text"}},
			{Capabilities: []string{"text"}},
		}},
		{SnapName: "qwen3"},
	})

	output, err := cmd.outputJSON(results)
	if err != nil {
		panic(err)
	}
	fmt.Print(output)

	// Output:
	// {
	//   "results": [
	//     {
	//       "name": "gemma4",
	//       "capabilities": [
	//         "text",
	//         "vision"
	//       ]
	//     },
	//     {
	//       "name": "qwen3",
	//       "capabilities": []
	//     }
	//   ]
	// }
}

func Example_findCommand_outputTable() {
	cmd := findCommand{}
	results := buildFindResults([]snapcatalog.Entry{
		{SnapName: "gemma4", Models: []snapcatalog.Model{
			{Capabilities: []string{"vision", "text"}},
			{Capabilities: []string{"text"}},
		}},
		{SnapName: "qwen3"},
	})

	output, err := cmd.outputTable(results)
	if err != nil {
		panic(err)
	}
	fmt.Print(output)

	// Output:
	// PROVIDER  CAPABILITIES
	// gemma4    text, vision
	// qwen3     -
}

func TestFindTableWidth(t *testing.T) {
	for _, test := range []struct {
		name  string
		entry snapcatalog.Entry
	}{
		{
			name: "engines omitted",
			entry: snapcatalog.Entry{
				SnapName: "nemotron-3-5-bolt",
				Engines: []snapcatalog.Engine{
					{Name: "amd-gpu"}, {Name: "cpu"}, {Name: "intel-cpu"},
					{Name: "intel-gpu"}, {Name: "intel-onemkl"}, {Name: "nvidia-gpu"},
				},
				Models: []snapcatalog.Model{{Capabilities: []string{"text", "vision", "thinking", "tools"}}},
			},
		},
		{
			name: "long capabilities and name",
			entry: snapcatalog.Entry{
				SnapName: strings.Repeat("long-name-", 8),
				Engines:  []snapcatalog.Engine{{Name: "nvidia-gpu"}},
				Models:   []snapcatalog.Model{{Capabilities: []string{strings.Repeat("capability", 12)}}},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := (&findCommand{}).outputTable(buildFindResults([]snapcatalog.Entry{test.entry}))
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
			if len(lines) != 2 {
				t.Fatalf("expected header and one truncated row, got %q", got)
			}
			for _, line := range lines {
				if width := runewidth.StringWidth(line); width > 80 {
					t.Fatalf("line width %d exceeds 80: %q", width, line)
				}
			}
		})
	}
}

func TestFindNoMatches(t *testing.T) {
	for _, test := range []struct {
		name       string
		result     string
		format     string
		wantStdout string
		wantStderr string
	}{
		{name: "empty store results", result: `[]`, wantStderr: "No provider matched the query \"unknown\"\n"},
		{name: "no catalogue matches", result: `[{"name":"box-linux"}]`, wantStderr: "No provider matched the query \"unknown\"\n"},
		{name: "json empty array", result: `[]`, format: "json", wantStdout: "{\n  \"results\": []\n}\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, stdout, stderr := newTestContext()
			ctx.SnapCatalog = snapcatalog.WriteFakeCatalog(t, `[{"snap":"gemma4"}]`)
			socket := filepath.Join(t.TempDir(), "snapd.socket")
			listener, err := net.Listen("unix", socket)
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if _, err := fmt.Fprintf(w, `{"type":"sync","result":%s}`, test.result); err != nil {
					t.Errorf("writing find response: %v", err)
				}
			}))
			if err := server.Listener.Close(); err != nil {
				t.Fatal(err)
			}
			server.Listener = listener
			server.Start()
			t.Cleanup(server.Close)
			ctx.SnapdClient = &snapd.Client{Socket: socket}

			args := []string{"unknown"}
			if test.format != "" {
				args = append(args, "--format="+test.format)
			}
			if err := execute(Find(ctx), args...); err != nil {
				t.Fatalf("expected successful empty search: %v", err)
			}
			if got := stdout.String(); got != test.wantStdout {
				t.Fatalf("unexpected stdout %q", got)
			}
			if got := stderr.String(); got != test.wantStderr {
				t.Fatalf("unexpected stderr: want %q, got %q", test.wantStderr, got)
			}
		})
	}
}

func TestFindListsCatalogueWithoutQuery(t *testing.T) {
	for _, args := range [][]string{nil, {""}, {"   "}, {"", " "}} {
		t.Run(fmt.Sprint(args), func(t *testing.T) {
			ctx, stdout, stderr := newTestContext()
			ctx.SnapCatalog = snapcatalog.WriteFakeCatalog(t, `[{"snap":"qwen3"},{"snap":"gemma4"}]`)
			if err := execute(Find(ctx), args...); err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf("%-10s%s\n", "PROVIDER", "CAPABILITIES") +
				fmt.Sprintf("%-10s%s\n", "gemma4", "-") +
				fmt.Sprintf("%-10s%s\n", "qwen3", "-")
			if got := stdout.String(); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
			wantStderr := "\n" + `Hint: Run "inference info <provider>" for details.` + "\n"
			if got := stderr.String(); got != wantStderr {
				t.Fatalf("unexpected stderr: want %q, got %q", wantStderr, got)
			}
		})
	}
}

func TestFindEmptyCatalogueWithoutQuery(t *testing.T) {
	ctx, stdout, stderr := newTestContext()
	ctx.SnapCatalog = snapcatalog.WriteFakeCatalog(t, `[]`)
	if err := execute(Find(ctx)); err != nil {
		t.Fatal(err)
	}
	wantStderr := "No provider matched the query \"\"\n"
	if stdout.Len() != 0 || stderr.String() != wantStderr {
		t.Fatalf("unexpected stdout %q, stderr %q (want stderr %q)", stdout.String(), stderr.String(), wantStderr)
	}
}

func TestFindCatalogError(t *testing.T) {
	ctx, stdout, _ := newTestContext()
	ctx.SnapCatalog = snapcatalog.WriteFakeCatalog(t, `{`)
	err := execute(Find(ctx), "gemma")
	wantErr := "decoding published snap catalog"
	if err == nil || !strings.Contains(err.Error(), wantErr) {
		t.Fatalf("unexpected error: want error containing %q, got %v", wantErr, err)
	}
	if stdout.Len() != 0 {
		t.Fatalf("unexpected output %q", stdout.String())
	}
}

func TestFindSnapdError(t *testing.T) {
	ctx, stdout, _ := newTestContext()
	ctx.SnapCatalog = snapcatalog.WriteFakeCatalog(t, `[]`)
	ctx.SnapdClient = &snapd.Client{Socket: filepath.Join(t.TempDir(), "missing.socket")}
	if err := execute(Find(ctx), "gemma"); err == nil {
		t.Fatal("expected snapd error")
	}
	if stdout.Len() != 0 {
		t.Fatalf("unexpected output %q", stdout.String())
	}
}

func TestFindJSONCatalogue(t *testing.T) {
	for _, test := range []struct {
		name    string
		catalog string
		want    int
	}{
		{name: "populated", catalog: `[{"snap":"gemma4","models":[{"capabilities":["vision","text"]}]},{"snap":"qwen3"}]`, want: 2},
		{name: "empty", catalog: `[]`, want: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, stdout, stderr := newTestContext()
			ctx.SnapCatalog = snapcatalog.WriteFakeCatalog(t, test.catalog)
			if err := execute(Find(ctx), "--format=json"); err != nil {
				t.Fatal(err)
			}
			var out findOutput
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatalf("invalid JSON %q: %v", stdout.String(), err)
			}
			if len(out.Results) != test.want {
				t.Fatalf("expected %d results, got %d: %q", test.want, len(out.Results), stdout.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("expected empty stderr, got %q", stderr.String())
			}
		})
	}
}

func Example_findCommand_queryJSON() {
	ctx, stdout, stderr := newTestContext()
	dir, err := os.MkdirTemp("", "inference-find-example")
	if err != nil {
		panic(err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			panic(err)
		}
	}()
	catalogPath := filepath.Join(dir, snapcatalog.Filename)
	catalog := `[
		{"snap":"gemma4","models":[{"capabilities":["vision","text"]}]},
		{"snap":"qwen3"}
	]`
	if err := os.WriteFile(catalogPath, []byte(catalog), 0o600); err != nil {
		panic(err)
	}
	ctx.SnapCatalog = &snapcatalog.Reader{Path: catalogPath}
	socket := filepath.Join(dir, "snapd.socket")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		panic(err)
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/v2/find" || request.URL.Query().Get("q") != "Gemma 4" {
			http.Error(w, "unexpected find request", http.StatusBadRequest)
			return
		}
		if _, err := fmt.Fprint(w, `{"type":"sync","result":[{"name":"box-linux"},{"name":"gemma4"}]}`); err != nil {
			panic(err)
		}
	}))
	if err := server.Listener.Close(); err != nil {
		panic(err)
	}
	server.Listener = listener
	server.Start()
	defer server.Close()
	ctx.SnapdClient = &snapd.Client{Socket: socket}

	if err := execute(Find(ctx), "Gemma", "4", "--format=json"); err != nil {
		panic(err)
	}
	if stderr.Len() != 0 {
		panic(fmt.Sprintf("unexpected stderr: %q", stderr.String()))
	}
	fmt.Print(stdout.String())

	// Output:
	// {
	//   "results": [
	//     {
	//       "name": "gemma4",
	//       "capabilities": [
	//         "text",
	//         "vision"
	//       ]
	//     }
	//   ]
	// }
}
