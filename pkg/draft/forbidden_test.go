package draft

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// forbiddenTokens may not appear in any non-test source file (SC6, SC11): no
// synthetic keyboard or mouse input, no scripting bridge, nothing that brings
// an app forward, and nothing that names or confirms a send. Matched without
// regard to case.
var forbiddenTokens = []string{
	"CGEventPost", "CGEventPostToPid", "CGEventCreateKeyboardEvent", "CGEventCreateMouseEvent",
	"CGEventCreateScrollWheelEvent", "keystroke", "key code", "osascript", "activateWithOptions",
	".activate(", "NSApplicationActivate", "AXRaise", "kAXRaiseAction", `"Send"`, "AXConfirm",
}

// scrollDefinition is the one definition the scroll action constant may have. The constant is
// allowed in AXUIElementPerformAction beside kAXPressAction, so pinning its value keeps it from
// standing in for any other action.
const scrollDefinition = `#define WA_SCROLL_TO_VISIBLE_ACTION CFSTR("AXScrollToVisible")`

// scrollDefine matches any definition of the scroll action constant, capturing its value.
var scrollDefine = regexp.MustCompile(`#define\s+WA_SCROLL_TO_VISIBLE_ACTION\s+(.*)`)

// ident matches a C identifier, for the call patterns below.
const ident = `[A-Za-z_][A-Za-z0-9_]*`

// restrictedCalls are the Accessibility calls that change WhatsApp. Each may
// appear only in pkg/draft/ax, only as a direct call, and only with an
// allowed constant: the only actions are a press and scrolling an element into
// view, and the only attribute set is the message box's value (never focus,
// frontmost or anything else).
var restrictedCalls = []struct {
	fn      string
	allowed []string
	call    *regexp.Regexp // one call, capturing the constant argument
}{
	{"AXUIElementPerformAction", []string{"kAXPressAction", "WA_SCROLL_TO_VISIBLE_ACTION"},
		regexp.MustCompile(`AXUIElementPerformAction\s*\(\s*` + ident + `\s*,\s*(` + ident + `)\s*\)`)},
	{"AXUIElementSetAttributeValue", []string{"kAXValueAttribute"},
		regexp.MustCompile(`AXUIElementSetAttributeValue\s*\(\s*` + ident + `\s*,\s*(` + ident + `)\s*,\s*` + ident + `\s*\)`)},
}

// repoRoot walks up from this package to the directory holding go.mod.
func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir, "go.mod not found")
		dir = parent
	}
}

// sourceFiles returns every non-test .go, .m, .c and .h file under root,
// relative to it. Directories whose name starts with "." (tool state and
// untracked scratch areas such as spike code) and docs/ are skipped.
func sourceFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || rel == "docs") {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(path) {
		case ".go", ".m", ".c", ".h":
		default:
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		files = append(files, rel)
		return nil
	})
	require.NoError(t, err)
	return files
}

// violations returns a description of each forbidden use in one file's text.
func violations(rel, text string) []string {
	var out []string
	lower := strings.ToLower(text)
	for _, tok := range forbiddenTokens {
		if strings.Contains(lower, strings.ToLower(tok)) {
			out = append(out, rel+": contains forbidden "+tok)
		}
	}
	for _, r := range restrictedCalls {
		n := strings.Count(text, r.fn)
		if n == 0 {
			continue
		}
		if filepath.ToSlash(filepath.Dir(rel)) != "pkg/draft/ax" {
			out = append(out, rel+": "+r.fn+" outside pkg/draft/ax")
			continue
		}
		calls := r.call.FindAllStringSubmatch(text, -1)
		if len(calls) != n {
			out = append(out, rel+": "+r.fn+" used other than as a direct call with a constant")
		}
		for _, c := range calls {
			if !slices.Contains(r.allowed, c[1]) {
				out = append(out, rel+": "+r.fn+" with "+c[1])
			}
		}
	}
	for _, m := range scrollDefine.FindAllString(text, -1) {
		if strings.TrimSpace(m) != scrollDefinition {
			out = append(out, rel+": WA_SCROLL_TO_VISIBLE_ACTION defined as other than AXScrollToVisible")
		}
	}
	return out
}

func TestNoForbiddenAPIs(t *testing.T) {
	root := repoRoot(t)
	files := sourceFiles(t, root)
	// Positive control on the scroll constant: it is defined, as the one action it may be.
	c, err := os.ReadFile(filepath.Join(root, "pkg", "draft", "ax", "ax_darwin.c"))
	require.NoError(t, err)
	require.True(t, strings.Contains(string(c), scrollDefinition), "pkg/draft/ax/ax_darwin.c does not define %s", scrollDefinition)
	// Positive controls on the walk: these files must be among those scanned.
	for _, want := range []string{"main.go", "pkg/draft/draft.go", "pkg/draft/ax/ax.go", "pkg/draft/ax/ax_darwin.c"} {
		require.Contains(t, files, filepath.FromSlash(want), "walk missed %s", want)
	}
	var bad []string
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(root, rel))
		require.NoError(t, err)
		bad = append(bad, violations(rel, string(b))...)
	}
	require.Empty(t, bad)
}

// TestViolationsCatchesEachRule proves the checker can fail: each planted use is reported.
func TestViolationsCatchesEachRule(t *testing.T) {
	for _, tok := range forbiddenTokens {
		require.NotEmpty(t, violations("pkg/x/a.go", "// "+tok+"\n"), tok)
	}
	require.NotEmpty(t, violations("pkg/x/a.c", "AXUIElementPerformAction(el, kAXPressAction);"), "outside ax")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", "AXUIElementPerformAction(el, kAXShowMenuAction);"), "other action")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", "AXUIElementPerformAction(el, action);"), "variable action")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", `AXUIElementPerformAction(el, CFSTR("AXPress"));`), "indirect action")
	require.Empty(t, violations("pkg/draft/ax/a.c", "rc = AXUIElementPerformAction(match, kAXPressAction);"))
	require.Empty(t, violations("pkg/draft/ax/a.c", "rc = AXUIElementPerformAction(match, WA_SCROLL_TO_VISIBLE_ACTION);"))
	require.NotEmpty(t, violations("pkg/x/a.c", "AXUIElementPerformAction(el, WA_SCROLL_TO_VISIBLE_ACTION);"), "scroll outside ax")
	require.Empty(t, violations("pkg/draft/ax/a.c", scrollDefinition))
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", `#define WA_SCROLL_TO_VISIBLE_ACTION CFSTR("AXShowMenu")`),
		"scroll constant redefined as another action")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", `#define WA_SCROLL_TO_VISIBLE_ACTION kAXPickAction`),
		"scroll constant redefined as another action")

	setValue := "AXError err = AXUIElementSetAttributeValue(el, kAXValueAttribute, s);"
	require.NotEmpty(t, violations("pkg/x/a.c", setValue), "set outside ax")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", "AXUIElementSetAttributeValue(el, kAXFocusedAttribute, kCFBooleanTrue);"),
		"other attribute")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", "AXUIElementSetAttributeValue(app, kAXFrontmostAttribute, kCFBooleanTrue);"),
		"frontmost")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", "AXUIElementSetAttributeValue(el, attr, s);"), "variable attribute")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", `AXUIElementSetAttributeValue(el, CFSTR("AXValue"), s);`), "indirect attribute")
	require.Empty(t, violations("pkg/draft/ax/a.c", setValue))
}
