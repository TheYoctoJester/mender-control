// Command admin is the operations CLI for Mender Control. It runs against
// the same database as cmd/api and is used for first-admin creation and ops
// tasks that don't fit cleanly behind the HTTP API.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/TheYoctoJester/mender-control/internal/auth"
	"github.com/TheYoctoJester/mender-control/internal/config"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "mender-control admin %s: %v\n", version, err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printUsage(stderr)
		return errors.New("no subcommand")
	}
	switch args[0] {
	case "version", "-v", "--version":
		fmt.Fprintln(stdout, version)
		return nil
	case "user":
		if len(args) < 2 {
			return errors.New("usage: admin user <subcommand>")
		}
		switch args[1] {
		case "create-admin":
			return runCreateAdmin(args[2:], stdin, stdout)
		default:
			return fmt.Errorf("unknown user subcommand: %s", args[1])
		}
	case "help", "-h", "--help":
		printUsage(stdout)
		return nil
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown subcommand: %s", args[0])
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: mender-control admin <subcommand> [options]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "subcommands:")
	fmt.Fprintln(w, "  version                  print version and exit")
	fmt.Fprintln(w, "  user create-admin        create the first platform admin user")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "user create-admin options:")
	fmt.Fprintln(w, "  --email <addr>           required; lowercase RFC 5322 address")
	fmt.Fprintln(w, "  --display-name <name>    required; up to 256 characters")
	fmt.Fprintln(w, "  --password-stdin         read password from stdin (one line)")
}

func runCreateAdmin(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("create-admin", flag.ContinueOnError)
	email := fs.String("email", "", "lowercase email")
	displayName := fs.String("display-name", "", "user-visible display name")
	passwordStdin := fs.Bool("password-stdin", false, "read password from stdin")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *email == "" || *displayName == "" {
		return errors.New("--email and --display-name are required")
	}
	if !*passwordStdin {
		return errors.New("--password-stdin is required (interactive prompt is not implemented in slice 1)")
	}

	password, err := readPassword(stdin)
	if err != nil {
		return fmt.Errorf("reading password: %w", err)
	}
	if password == "" {
		return errors.New("empty password")
	}

	cfg, err := config.Load(config.LoadOptions{})
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	ctx := context.Background()
	if migErr := postgres.MigrateUp(cfg.Database.URL); migErr != nil {
		return fmt.Errorf("applying migrations: %w", migErr)
	}

	pool, err := postgres.NewPool(ctx, postgres.PoolConfig{
		URL:      cfg.Database.URL,
		MaxConns: 4,
		AppName:  "mender-control-admin",
	})
	if err != nil {
		return fmt.Errorf("opening pgx pool: %w", err)
	}
	defer pool.Close()

	repo := postgres.NewUserRepository(pool)
	orgs := postgres.NewOrganizationRepository(pool)
	hasher := auth.NewBcryptHasher(cfg.Auth.BcryptCost)
	svc := user.NewService(repo)

	u, err := svc.Create(ctx, user.CreateInput{
		Email:       *email,
		DisplayName: *displayName,
		Role:        user.RolePlatformAdmin,
		Password:    password,
	}, hasher)
	if err != nil {
		return fmt.Errorf("creating admin: %w", err)
	}

	// Add the new admin to the Default Organization as an org
	// admin, mirroring the API's POST /users behavior. Without this
	// step a fresh platform admin can sign in but sees nothing on
	// /me/devices and has no claim queue. Best-effort: the user
	// row exists either way.
	if err := orgs.AddMember(ctx, u.ID, organization.DefaultOrganizationID, organization.RoleAdmin); err != nil {
		fmt.Fprintf(stdout,
			"warning: created user %s but failed to add to Default Organization: %v\n",
			u.Email, err)
	}

	fmt.Fprintf(stdout, "created platform admin %s (id=%s)\n", u.Email, u.ID)
	return nil
}

// readPassword reads a single line from r, stripping the trailing newline. It
// does NOT disable terminal echo; callers must pipe the password in or run
// inside a wrapper that does.
func readPassword(r io.Reader) (string, error) {
	br := bufio.NewReader(r)
	line, err := br.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
