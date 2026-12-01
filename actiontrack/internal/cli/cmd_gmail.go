package cli

import (
	"context"
	"fmt"
	"io"

	"golang.org/x/oauth2"

	"actiontrack/internal/gmail"

	"github.com/spf13/cobra"
)

func init() { register(newGmailAuthCmd) }

// Drafter creates a Gmail draft and returns its id. *gmail.Client is the real
// implementation; tests inject a fake so no network call is ever made.
type Drafter interface {
	CreateDraft(ctx context.Context, m gmail.Message) (string, error)
}

// DrafterFactory builds a Drafter from the OAuth client file and token cache
// paths. It fails with a message naming the missing setup step.
type DrafterFactory func(ctx context.Context, credentialsPath, tokenPath string) (Drafter, error)

// LoginFunc runs the interactive browser login and returns the new token.
type LoginFunc func(ctx context.Context, creds gmail.Credentials, out io.Writer) (*oauth2.Token, error)

func defaultDrafter(ctx context.Context, credentialsPath, tokenPath string) (Drafter, error) {
	creds, err := gmail.LoadCredentials(credentialsPath)
	if err != nil {
		return nil, err
	}
	hc, err := gmail.NewHTTPClient(ctx, creds, tokenPath)
	if err != nil {
		return nil, err
	}
	return &gmail.Client{HTTP: hc}, nil
}

func defaultLogin(ctx context.Context, creds gmail.Credentials, out io.Writer) (*oauth2.Token, error) {
	return gmail.Login(ctx, creds, gmail.LoginOptions{Out: out})
}

// newGmailAuthCmd signs the user in to Gmail once and caches the token next to
// the database. It does not create or change any mail.
func newGmailAuthCmd(st *State) *cobra.Command {
	var credentialsFlag string
	cmd := &cobra.Command{
		Use:   "gmail-auth",
		Short: "Sign in to Gmail once (browser login) so followup --create-draft can create drafts",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return Usagef("gmail-auth takes no arguments, got %q", args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := gmail.CredentialsPath(credentialsFlag, st.env.Getenv)
			creds, err := gmail.LoadCredentials(path)
			if err != nil {
				return err
			}
			login := st.env.Login
			if login == nil {
				login = defaultLogin
			}
			out := cmd.OutOrStdout()
			tok, err := login(cmd.Context(), creds, out)
			if err != nil {
				return fmt.Errorf("gmail login: %w", err)
			}
			tokenPath := gmail.TokenPath(st.Options.DBPath)
			if err := gmail.SaveToken(tokenPath, tok); err != nil {
				return fmt.Errorf("save gmail token: %w", err)
			}
			fmt.Fprintf(out, "Gmail authorization saved to %s.\nNext: actiontrack followup --owner \"<full name>\" --create-draft\n", tokenPath)
			return nil
		},
	}
	cmd.Flags().StringVar(&credentialsFlag, "gmail-credentials", "", "path to the Google client credentials JSON (env ACTIONTRACK_GMAIL_CREDENTIALS)")
	return cmd
}
