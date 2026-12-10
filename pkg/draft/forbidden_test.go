package draft

import (
	"fmt"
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

// actionHomes is where each allowed action may be performed: the C function
// that must contain the call, and how many calls it holds. The press is
// performed only on a confirmed chat row (wa_press_row) and the Archived
// entry (wa_press_archived), and the scroll only on a chat row
// (wa_scroll_row). The real source must have exactly these call sites.
var actionHomes = map[string]map[string]int{
	"kAXPressAction":              {"wa_press_row": 1, "wa_press_archived": 1},
	"WA_SCROLL_TO_VISIBLE_ACTION": {"wa_scroll_row": 1},
}

// appleConstantDirective matches a preprocessor line that defines or undefines
// one of the SDK's kAX constants, which could turn an allowed name into another action.
var appleConstantDirective = regexp.MustCompile(`(?m)^[ \t]*#[ \t]*(define|undef)[ \t]+kAX`)

// performCall matches one AXUIElementPerformAction call, capturing its action.
var performCall = regexp.MustCompile(`AXUIElementPerformAction\s*\(\s*` + ident + `\s*,\s*(` + ident + `)\s*\)`)

// funcHead matches the start of a C function definition at the start of a
// line, capturing its name; the body starts at the match's closing brace.
var funcHead = regexp.MustCompile(`(?m)^[A-Za-z_][A-Za-z0-9_ \t\*]*?\b(` + ident + `)\s*\([^;{}()]*\)\s*\{`)

// actionSite is one AXUIElementPerformAction call: the function holding it
// ("" if none) and its action.
type actionSite struct{ fn, action string }

// actionSites returns every AXUIElementPerformAction call in C source text,
// with the function whose body holds it, found by matching braces.
func actionSites(text string) []actionSite {
	type span struct {
		name       string
		start, end int
	}
	var funcs []span
	for _, m := range funcHead.FindAllStringSubmatchIndex(text, -1) {
		depth, end := 0, len(text)
		for i := m[1] - 1; i < len(text); i++ {
			switch text[i] {
			case '{':
				depth++
			case '}':
				depth--
			}
			if depth == 0 {
				end = i
				break
			}
		}
		funcs = append(funcs, span{text[m[2]:m[3]], m[1], end})
	}
	var sites []actionSite
	for _, m := range performCall.FindAllStringSubmatchIndex(text, -1) {
		site := actionSite{action: text[m[2]:m[3]]}
		for _, f := range funcs {
			if m[0] >= f.start && m[0] < f.end {
				site.fn = f.name
			}
		}
		sites = append(sites, site)
	}
	return sites
}

// misplacedActionSites describes each call that is not in a home of its
// action, or is one more than its home allows.
func misplacedActionSites(sites []actionSite) []string {
	var out []string
	seen := map[actionSite]int{}
	for _, s := range sites {
		seen[s]++
		homes, ok := actionHomes[s.action]
		switch {
		case !ok: // reported as a disallowed action
		case homes[s.fn] == 0:
			out = append(out, fmt.Sprintf("%s performed in %q, which is not one of its functions", s.action, s.fn))
		case seen[s] > homes[s.fn]:
			out = append(out, fmt.Sprintf("%s performed more than %d time(s) in %s", s.action, homes[s.fn], s.fn))
		}
	}
	return out
}

// missingActionSites describes each allowed call site the source lacks.
func missingActionSites(sites []actionSite) []string {
	var out []string
	for action, homes := range actionHomes {
		for fn, n := range homes {
			got := 0
			for _, s := range sites {
				if s == (actionSite{fn, action}) {
					got++
				}
			}
			if got != n {
				out = append(out, fmt.Sprintf("%s: want %d call(s) in %s, found %d", action, n, fn, got))
			}
		}
	}
	return out
}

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
	{"AXUIElementPerformAction", []string{"kAXPressAction", "WA_SCROLL_TO_VISIBLE_ACTION"}, performCall},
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
	if filepath.ToSlash(filepath.Dir(rel)) == "pkg/draft/ax" {
		for _, m := range misplacedActionSites(actionSites(text)) {
			out = append(out, rel+": "+m)
		}
	}
	if appleConstantDirective.MatchString(text) {
		out = append(out, rel+": defines or undefines an SDK kAX constant")
	}
	for _, m := range scrollDefine.FindAllString(text, -1) {
		if strings.TrimSpace(m) != scrollDefinition {
			out = append(out, rel+": WA_SCROLL_TO_VISIBLE_ACTION defined as other than AXScrollToVisible")
		}
	}
	return out
}

// inFunc wraps body in a C function definition named name.
func inFunc(name, body string) string {
	return "int " + name + "(AXUIElementRef list, const char *description) {\n\t" + body + "\n}\n"
}

// TestActionSitesMustAllBePresent: the scan of the real source requires each allowed call site,
// so moving or deleting one is noticed rather than read as a clean result.
func TestActionSitesMustAllBePresent(t *testing.T) {
	all := inFunc("wa_press_row", "AXUIElementPerformAction(m, kAXPressAction);") +
		inFunc("wa_press_archived", "AXUIElementPerformAction(m, kAXPressAction);") +
		inFunc("wa_scroll_row", "AXUIElementPerformAction(m, WA_SCROLL_TO_VISIBLE_ACTION);")
	require.Empty(t, missingActionSites(actionSites(all)))
	require.NotEmpty(t, missingActionSites(actionSites(inFunc("wa_press_row", "AXUIElementPerformAction(m, kAXPressAction);"))))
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
	var sites []actionSite
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(root, rel))
		require.NoError(t, err)
		bad = append(bad, violations(rel, string(b))...)
		sites = append(sites, actionSites(string(b))...)
	}
	require.Empty(t, bad)
	require.Empty(t, missingActionSites(sites))
}

// TestViolationsCatchesEachRule proves the checker can fail: each planted use is reported.
func TestViolationsCatchesEachRule(t *testing.T) {
	for _, tok := range forbiddenTokens {
		require.NotEmpty(t, violations("pkg/x/a.go", "// "+tok+"\n"), tok)
	}
	require.NotEmpty(t, violations("pkg/x/a.c", inFunc("wa_press_row", "AXUIElementPerformAction(el, kAXPressAction);")), "outside ax")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", inFunc("wa_press_row", "AXUIElementPerformAction(el, kAXShowMenuAction);")),
		"other action")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", inFunc("wa_press_row", "AXUIElementPerformAction(el, action);")), "variable action")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", inFunc("wa_press_row", `AXUIElementPerformAction(el, CFSTR("AXPress"));`)),
		"indirect action")
	press := "rc = AXUIElementPerformAction(match, kAXPressAction);"
	scroll := "rc = AXUIElementPerformAction(match, WA_SCROLL_TO_VISIBLE_ACTION);"
	require.Empty(t, violations("pkg/draft/ax/a.c", inFunc("wa_press_row", press)))
	require.Empty(t, violations("pkg/draft/ax/a.c", inFunc("wa_press_archived", press)))
	require.Empty(t, violations("pkg/draft/ax/a.c", inFunc("wa_scroll_row", scroll)))
	require.NotEmpty(t, violations("pkg/x/a.c", inFunc("wa_scroll_row", scroll)), "scroll outside ax")

	// Each action only where it belongs, so one cannot be swapped for the other.
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", inFunc("wa_scroll_row", press)), "press where the scroll belongs")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", inFunc("wa_press_row", scroll)), "scroll where a press belongs")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", inFunc("helper", press)), "press in another function")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", inFunc("helper", scroll)), "scroll in another function")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", press), "press outside any function")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", inFunc("wa_press_row", press+"\n\t"+press)), "two presses in one function")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", inFunc("wa_scroll_row", scroll)+inFunc("wa_scroll_row", scroll)),
		"two scroll functions")

	require.Empty(t, violations("pkg/draft/ax/a.c", scrollDefinition))
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", `#define WA_SCROLL_TO_VISIBLE_ACTION CFSTR("AXShowMenu")`),
		"scroll constant redefined as another action")
	require.NotEmpty(t, violations("pkg/draft/ax/a.c", `#define WA_SCROLL_TO_VISIBLE_ACTION kAXPickAction`),
		"scroll constant redefined as another action")
	// Apple's constants cannot be redefined either.
	for _, def := range []string{`#define kAXPressAction CFSTR("AXShowMenu")`, "#undef kAXPressAction", "#  define kAXValueAttribute x"} {
		require.NotEmpty(t, violations("pkg/draft/ax/a.c", def), def)
	}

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
