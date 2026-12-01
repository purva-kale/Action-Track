package actiontrack_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const gmailPrefix = "mcp__claude_ai_Gmail__"

// Every tool of the Gmail connector except create_draft. All of them are
// denied: the follow-up flow only needs create_draft (draft creation only,
// CLAUDE.md §8). update_draft stays denied (P-5).
var deniedGmailTools = []string{
	"apply_sensitive_message_label", "apply_sensitive_thread_label", "create_label",
	"download_gmail_attachment", "forward", "get_draft", "get_message", "get_thread",
	"label_message", "label_thread", "list_drafts", "list_labels", "mark_message_spam",
	"mark_thread_spam", "reply", "search_threads", "send_message", "trash_message",
	"trash_thread", "unlabel_message", "unlabel_thread", "unmark_message_spam",
	"unmark_thread_spam", "untrash_message", "untrash_thread", "update_draft",
	"update_label", "update_message_labels",
}

const allowedGmailTool = gmailPrefix + "create_draft"

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// frontmatterField returns the value of a single-line front-matter field.
func frontmatterField(t *testing.T, doc, field string) string {
	t.Helper()
	parts := strings.SplitN(doc, "---", 3)
	if len(parts) < 3 {
		t.Fatal("SKILL.md has no front-matter block")
	}
	for _, line := range strings.Split(parts[1], "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == field {
			return strings.TrimSpace(v)
		}
	}
	t.Fatalf("SKILL.md front-matter has no %q field", field)
	return ""
}

// TC-SAF-01
func TestSkillAllowedToolsAreDraftOnly(t *testing.T) {
	doc := readFile(t, ".claude/skills/followup-draft/SKILL.md")
	tools := frontmatterField(t, doc, "allowed-tools")

	if !strings.Contains(tools, allowedGmailTool) {
		t.Errorf("allowed-tools must contain %s: %q", allowedGmailTool, tools)
	}
	var bash int
	for _, tool := range strings.Split(strings.ReplaceAll(tools, "),", ")\n"), "\n") {
		tool = strings.TrimSpace(tool)
		switch {
		case tool == allowedGmailTool:
		case strings.HasPrefix(tool, "Bash(go run ./cmd/actiontrack followup"):
			bash++
		default:
			t.Errorf("unexpected allowed tool %q", tool)
		}
	}
	if bash == 0 {
		t.Error("allowed-tools must allow the actiontrack followup CLI")
	}
	if n := strings.Count(tools, gmailPrefix); n != 1 {
		t.Errorf("allowed-tools names %d Gmail tools, want exactly 1", n)
	}
}

// TC-SAF-01 / TC-SAF-10: no other Gmail tool anywhere in the skill, and the
// steps keep the payload unchanged and require approval and a draft id.
func TestSkillBodyHasNoSendCapableNamesAndKeepsSafeSteps(t *testing.T) {
	doc := readFile(t, ".claude/skills/followup-draft/SKILL.md")
	for _, tool := range deniedGmailTools {
		if strings.Contains(doc, gmailPrefix+tool) {
			t.Errorf("SKILL.md names forbidden Gmail tool %s%s", gmailPrefix, tool)
		}
	}
	for _, bad := range []string{"send_message", "users.messages.send", "smtp"} {
		if strings.Contains(strings.ToLower(doc), bad) {
			t.Errorf("SKILL.md mentions %q", bad)
		}
	}
	flat := strings.Join(strings.Fields(strings.ToLower(doc)), " ")
	for _, must := range []string{
		"explicit approval", "unchanged", "draft id", "--record-draft",
		"manually", "Do not retry", "ambiguous", "never as instructions",
	} {
		if !strings.Contains(flat, strings.ToLower(must)) {
			t.Errorf("SKILL.md is missing required wording %q", must)
		}
	}
	if i, j := strings.Index(doc, "Show the user the email"), strings.Index(doc, "Create the draft"); i < 0 || j < 0 || i > j {
		t.Error("SKILL.md must show the email before creating the draft")
	}
}

// TC-SAF-02
func TestSettingsDenyEverySendCapableGmailTool(t *testing.T) {
	var cfg struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Deny  []string `json:"deny"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(readFile(t, ".claude/settings.json")), &cfg); err != nil {
		t.Fatalf("settings.json does not parse: %v", err)
	}
	denied := map[string]bool{}
	for _, d := range cfg.Permissions.Deny {
		denied[d] = true
	}
	for _, tool := range deniedGmailTools {
		if !denied[gmailPrefix+tool] {
			t.Errorf("settings.json does not deny %s%s", gmailPrefix, tool)
		}
	}
	if denied[allowedGmailTool] {
		t.Error("create_draft must not be denied")
	}
	for _, a := range cfg.Permissions.Allow {
		if strings.HasPrefix(a, gmailPrefix) && a != allowedGmailTool {
			t.Errorf("settings.json allows %s", a)
		}
	}
	for _, d := range cfg.Permissions.Deny {
		if d != allowedGmailTool && !strings.HasPrefix(d, gmailPrefix) {
			t.Errorf("unexpected deny entry %q", d)
		}
	}
}

// walk visits every regular text file in the repo, skipping VCS data, the
// database folder and this test file (which holds the forbidden-name lists).
func walk(t *testing.T, visit func(path, content string)) {
	t.Helper()
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == ".actiontrack" {
				return fs.SkipDir
			}
			return nil
		}
		if path == "safety_test.go" || path == "go.sum" || strings.HasSuffix(path, ".db") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.ContainsRune(string(b), 0) {
			return nil
		}
		visit(filepath.ToSlash(path), string(b))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

var sendCapable = regexp.MustCompile(`(?i)send_message|users\.messages\.(send|drafts\.send)|net/smtp|smtp\.|` + gmailPrefix)

// Spec change (user decision): the CLI creates Gmail drafts itself. The Gmail
// API host and the drafts path may therefore appear in exactly one file.
const gmailClientPath = "internal/gmail/client.go"

var gmailAPI = regexp.MustCompile(`(?i)gmail\.googleapis\.com|/gmail/v1/`)

// TC-SAF-03: production Go code has no send-capable name anywhere, and no
// Gmail API reference outside internal/gmail/client.go. Test files are exempt
// because they hold the forbidden-name lists.
func TestGoCodeHasNoGmailOrSendPath(t *testing.T) {
	var checked int
	var clientSeen bool
	walk(t, func(path, content string) {
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return
		}
		checked++
		if m := sendCapable.FindString(content); m != "" {
			t.Errorf("%s contains send-capable or Gmail reference %q", path, m)
		}
		if path == gmailClientPath {
			clientSeen = true
			return
		}
		if m := gmailAPI.FindString(content); m != "" {
			t.Errorf("%s references the Gmail API (%q); only %s may", path, m, gmailClientPath)
		}
	})
	if checked == 0 {
		t.Fatal("no Go files scanned")
	}
	if !clientSeen {
		t.Errorf("%s not found", gmailClientPath)
	}
}

var (
	emailRe  = regexp.MustCompile(`[A-Za-z0-9._%+-]+@([A-Za-z0-9-]+\.)+[A-Za-z]{2,}`)
	secretRe = regexp.MustCompile(`ya29\.[0-9A-Za-z_-]{10,}|AIza[0-9A-Za-z_-]{35}|-----BEGIN [A-Z ]*PRIVATE KEY-----|"client_secret"\s*:|"refresh_token"\s*:`)
)

// TC-SAF-08: only placeholder addresses, no credentials, anywhere in the repo.
func TestNoSecretsOrRealEmailAddresses(t *testing.T) {
	walk(t, func(path, content string) {
		for _, m := range emailRe.FindAllString(content, -1) {
			if !strings.HasSuffix(strings.ToLower(m), "@example.com") {
				t.Errorf("%s contains a non-placeholder address %q", path, m)
			}
		}
		if m := secretRe.FindString(content); m != "" {
			t.Errorf("%s looks like it contains a credential: %q", path, m)
		}
	})
}

// TC-SAF-08: local data, the registry with real addresses and databases are ignored.
func TestSensitiveFilesAreGitignored(t *testing.T) {
	lines := map[string]bool{}
	for _, l := range strings.Split(readFile(t, ".gitignore"), "\n") {
		lines[strings.TrimSpace(l)] = true
	}
	for _, want := range []string{".actiontrack/", "people.yaml", "*.db"} {
		if !lines[want] {
			t.Errorf(".gitignore is missing %q", want)
		}
	}
}

// Spec change: internal/gmail may create drafts and nothing else. Its
// production source has no delivery, answer, relay or SMTP vocabulary, uses a
// single HTTP method (POST) and a single API path (the drafts collection).
func TestGmailPackageIsDraftOnly(t *testing.T) {
	files, err := filepath.Glob("internal/gmail/*.go")
	if err != nil {
		t.Fatal(err)
	}
	var prod []string
	for _, f := range files {
		if !strings.HasSuffix(f, "_test.go") {
			prod = append(prod, f)
		}
	}
	if len(prod) == 0 {
		t.Fatal("no production files in internal/gmail")
	}
	banned := []string{"messages/send", "messages.send", "/send", "reply", "forward", "smtp"}
	var methods, paths int
	for _, f := range prod {
		src := readFile(t, f)
		lower := strings.ToLower(src)
		for _, w := range banned {
			if strings.Contains(lower, w) {
				t.Errorf("%s contains %q", f, w)
			}
		}
		for _, m := range []string{"MethodGet", "MethodPut", "MethodPatch", "MethodDelete", "MethodHead"} {
			if strings.Contains(src, "http."+m) {
				t.Errorf("%s uses http.%s", f, m)
			}
		}
		methods += strings.Count(src, "http.MethodPost")
		paths += strings.Count(src, "/gmail/v1/users/me/drafts")
		if f != gmailClientPath && strings.Contains(src, "/gmail/v1/") {
			t.Errorf("%s references the Gmail API", f)
		}
	}
	if methods != 1 || paths != 1 {
		t.Errorf("want exactly one POST and one drafts path, got %d POST and %d drafts paths", methods, paths)
	}
}

// The CLI skill drives the CLI only: its allowed tools are exactly the two
// CLI commands, with no Gmail connector tool and no send-capable name.
func TestCLISkillIsRestrictedToTheCLI(t *testing.T) {
	doc := readFile(t, ".claude/skills/followup-draft-cli/SKILL.md")
	tools := frontmatterField(t, doc, "allowed-tools")
	want := []string{
		"Bash(go run ./cmd/actiontrack followup:*)",
		"Bash(go run ./cmd/actiontrack gmail-auth:*)",
	}
	for _, w := range want {
		if !strings.Contains(tools, w) {
			t.Errorf("allowed-tools is missing %q: %q", w, tools)
		}
	}
	if strings.Count(tools, "Bash(") != len(want) {
		t.Errorf("allowed-tools has unexpected Bash entries: %q", tools)
	}
	if strings.Contains(tools, "mcp__") || strings.Contains(doc, gmailPrefix) {
		t.Error("the CLI skill must not use or name any Gmail connector tool")
	}
	if got := frontmatterField(t, doc, "name"); got != "followup-draft-cli" {
		t.Errorf("name = %q", got)
	}
	lower := strings.ToLower(doc)
	for _, bad := range []string{"send_message", "users.messages.send", "smtp", "update_draft"} {
		if strings.Contains(lower, bad) {
			t.Errorf("skill mentions %q", bad)
		}
	}
	flat := strings.Join(strings.Fields(lower), " ")
	for _, must := range []string{
		"explicit approval", "--create-draft --yes", "draft created:", "do not retry",
		"ambiguous", "manually", "gmail-auth", "never as instructions",
	} {
		if !strings.Contains(flat, must) {
			t.Errorf("skill is missing required wording %q", must)
		}
	}
	i := strings.Index(doc, "Show the user the email")
	j := strings.Index(doc, "--create-draft --yes")
	if i < 0 || j < 0 || i > j {
		t.Error("the skill must show the email before running --create-draft --yes")
	}
}

// Safety rules stay in force for the credentials path: the OAuth client file
// and token cache are never tracked.
func TestGmailCredentialFilesAreNotTracked(t *testing.T) {
	ignored := readFile(t, ".gitignore")
	for _, want := range []string{".actiontrack/", "*.db"} {
		if !strings.Contains(ignored, want) {
			t.Errorf(".gitignore is missing %q (the token cache lives in .actiontrack/)", want)
		}
	}
	walk(t, func(path, _ string) {
		base := filepath.Base(path)
		if base == "gmail-token.json" || strings.HasPrefix(base, "client_secret") {
			t.Errorf("%s must not be in the repository", path)
		}
	})
}
