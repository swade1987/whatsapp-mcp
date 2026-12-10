//go:build darwin

package ax

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRowMethodsUseTheListShowing: reading, pressing and scrolling rows all go through chatList,
// so each works on whichever list of chats is showing, the main list or the Archived list, and
// none can look up the main list on its own and fail while Archived is showing. Checked on the
// source, because the lookup needs the real app.
func TestRowMethodsUseTheListShowing(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "ax.go", nil, 0)
	require.NoError(t, err)
	want := map[string]bool{"VisibleChatRows": false, "PressChatRow": false, "ScrollRowIntoView": false}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv == nil {
			continue
		}
		if _, ok := want[fd.Name.Name]; !ok {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				switch sel.Sel.Name {
				case "chatList":
					want[fd.Name.Name] = true
				case "find":
					assert.Fail(t, "looks up a list directly", "%s calls a.find; use a.chatList", fd.Name.Name)
				}
			}
			return true
		})
	}
	for name, uses := range want {
		assert.True(t, uses, "%s does not get its list from chatList", name)
	}
}
