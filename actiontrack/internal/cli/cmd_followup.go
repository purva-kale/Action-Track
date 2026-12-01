package cli

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"actiontrack/internal/app"
	"actiontrack/internal/email"
	"actiontrack/internal/people"

	"github.com/spf13/cobra"
)

func init() { register(newFollowupCmd) }

// newFollowupCmd builds the follow-up email for one owner. It only reads the
// local store and prints text or JSON; it never contacts any mail service. The
// Claude Code skill is what turns the payload into a draft.
func newFollowupCmd(st *State) *cobra.Command {
	var (
		owner       string
		asJSON      bool
		recordDraft bool
		hash        string
		draftID     string
		force       bool
	)
	cmd := &cobra.Command{
		Use:   "followup --owner <name>",
		Short: "Build a follow-up email for one owner (dry run; never sends)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(owner) == "" {
				return Usagef("--owner is required")
			}
			if !recordDraft && (hash != "" || draftID != "" || force) {
				return Usagef("--hash, --draft-id and --force are only valid with --record-draft")
			}
			ctx := cmd.Context()
			reg, err := loadRegistry(st)
			if err != nil {
				return err
			}
			person, err := fuResolveOwner(reg, owner)
			if err != nil {
				return err
			}
			db, err := openStore(ctx, st)
			if err != nil {
				return err
			}
			defer func() { _ = db.Close() }()

			out := cmd.OutOrStdout()
			if recordDraft {
				if strings.TrimSpace(draftID) == "" {
					return Usagef("--record-draft needs --draft-id (a draft is recorded only once a draft id exists)")
				}
				if !strings.HasPrefix(hash, "sha256:") {
					return Usagef("--record-draft needs --hash from the followup payload (sha256:...)")
				}
				// The state carries no wall clock (only cmd/ reads it), so the
				// as-of date, at midnight UTC, stands in for the record time.
				at := time.Date(st.Options.AsOf.Year(), st.Options.AsOf.Month(), st.Options.AsOf.Day(), 0, 0, 0, 0, time.UTC)
				rec, created, err := db.RecordDraft(ctx, person.Name, hash, draftID, at, force)
				if err != nil {
					return fmt.Errorf("record draft: %w", err)
				}
				switch {
				case created && force:
					fmt.Fprintf(out, "Draft %s recorded for %s (replaced any earlier record for this hash).\n", rec.DraftID, person.Name)
				case created:
					fmt.Fprintf(out, "Draft %s recorded for %s.\n", rec.DraftID, person.Name)
				default:
					fmt.Fprintf(out, "A draft for this exact email is already recorded as %s; nothing changed (use --force to replace the record).\n", rec.DraftID)
				}
				return nil
			}

			rows, err := app.List(ctx, db, app.ListFilter{}, st.Options.AsOf)
			if err != nil {
				return fmt.Errorf("list chains: %w", err)
			}
			views := make([]email.ChainView, 0, len(rows))
			for _, r := range rows {
				views = append(views, r.EmailView())
			}
			payload, err := email.Build(email.Owner{Name: person.Name, Email: person.Email}, views, st.Options.AsOf)
			if err != nil {
				if errors.Is(err, email.ErrNothingOpen) {
					fmt.Fprintf(out, "No open items for %s as of %s; no email to build.\n", person.Name, st.Options.AsOf)
					return nil
				}
				return err
			}
			if asJSON {
				b, err := payload.JSON()
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(out, string(b))
				return err
			}
			fuPrintDryRun(out, payload)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&owner, "owner", "", "registry person to build the email for (full name, alias or unique first name)")
	f.BoolVar(&asJSON, "json", false, "print the payload as JSON")
	f.BoolVar(&recordDraft, "record-draft", false, "record that a draft was created (needs --hash and --draft-id)")
	f.StringVar(&hash, "hash", "", "payload hash being recorded (with --record-draft)")
	f.StringVar(&draftID, "draft-id", "", "draft id confirmed by the mail connector (with --record-draft)")
	f.BoolVar(&force, "force", false, "replace an existing record for the same hash (with --record-draft)")
	return cmd
}

func fuPrintDryRun(w io.Writer, p email.Payload) {
	fmt.Fprintf(w, "To: %s\nSubject: %s\n\n%s\n", p.To, p.Subject, p.Body)
	fmt.Fprintf(w, "\n--\nDry run: nothing was sent or drafted. Hash: %s\n", p.Hash)
}

// fuResolveOwner maps the --owner argument to exactly one registry person:
// a full name or alias first, then a unique first name. An ambiguous first
// name lists candidates by name only.
func fuResolveOwner(reg *people.Registry, arg string) (people.Person, error) {
	want := strings.ToLower(strings.TrimSpace(arg))
	for _, p := range reg.People {
		if strings.ToLower(p.Name) == want {
			return p, nil
		}
	}
	var aliasHits []people.Person
	for _, p := range reg.People {
		for _, a := range p.Aliases {
			if strings.ToLower(strings.TrimSpace(a)) == want {
				aliasHits = append(aliasHits, p)
				break
			}
		}
	}
	if len(aliasHits) == 1 {
		return aliasHits[0], nil
	}
	hits := aliasHits
	if len(hits) == 0 {
		for _, p := range reg.People {
			if fields := strings.Fields(p.Name); len(fields) > 0 && strings.ToLower(fields[0]) == want {
				hits = append(hits, p)
			}
		}
	}
	switch len(hits) {
	case 0:
		return people.Person{}, fmt.Errorf("owner %q is not in the people registry", arg)
	case 1:
		return hits[0], nil
	}
	names := make([]string, 0, len(hits))
	for _, p := range hits {
		names = append(names, p.Name)
	}
	sort.Strings(names)
	return people.Person{}, fmt.Errorf("owner %q is ambiguous; use one of: %s", arg, strings.Join(names, ", "))
}
