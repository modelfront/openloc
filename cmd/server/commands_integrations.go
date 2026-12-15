package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"openloc/internal/ai"
	"openloc/internal/appstore"
	"openloc/internal/config"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/file"
	"openloc/internal/secrets"
	"openloc/pkg/extsign"
)

const integrationsUsage = `Usage:
  server integrations lock [-o file]
                            write integrations.lock from the integrations
                            store's list of pre-installed integrations
                            (APP_STORE_URL; no key), sorted by id, to stdout
                            or to file; with any integration listed, it also
                            pins the Store's current Store Terms, and with
                            -o writes them beside the file as
                            store-terms-<version>.json, which the image ships
  server integrations verify DIR
                            check each zip the lock in DIR pins as
                            "server migrate" would, without installing: its
                            SHA-256, a signature by the Store key compiled
                            into this server and the pre-installed mark
  server integrations check [--live]
                            read-only: for every organization, check that each
                            MT engine and AI engine row has its integration
                            installed, that an MT engine's options pass its
                            manifest, and that its key can be decrypted;
                            --live also runs check_key and languages (MT) or
                            models (AI) once per key. Prints counts per
                            provider, never an organization; exit status 1
                            when a check fails.
`

func runIntegrations(ctx context.Context, cfg config.Config, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("missing subcommand\n\n%s", integrationsUsage)
	}
	switch args[0] {
	case "lock":
		return runIntegrationsLock(ctx, cfg, args[1:], stdout)
	case "check":
		return runIntegrationsCheck(ctx, cfg, args[1:], stdout)
	case "verify":
		return runIntegrationsVerify(args[1:], stdout)
	default:
		return fmt.Errorf("unknown subcommand %q\n\n%s", args[0], integrationsUsage)
	}
}

func runIntegrationsLock(ctx context.Context, cfg config.Config, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("integrations lock", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	out := fs.String("o", "", "write to this file, not stdout")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w\n\n%s", err, integrationsUsage)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q\n\n%s", fs.Arg(0), integrationsUsage)
	}
	entries, err := extension.FetchLock(ctx, nil, cfg.AppStoreURL)
	if err != nil {
		return err
	}
	l := extension.Lock{Entries: entries}
	// The Store Terms come with the pre-installed integrations: an image
	// without any ships no terms, and no organization is asked.
	var terms []byte
	if len(entries) > 0 {
		pin, raw, err := extension.FetchTermsPin(ctx, nil, cfg.AppStoreURL)
		if err != nil {
			return err
		}
		l.Terms, terms = &pin, raw
	}
	lock := extension.FormatLockFile(l)
	if *out == "" {
		_, err = stdout.Write(lock)
		return err
	}
	if err := writeTermsFile(filepath.Dir(*out), l.Terms, terms); err != nil {
		return err
	}
	return os.WriteFile(*out, lock, 0o644)
}

// writeTermsFile puts the pinned Store Terms beside the lock, the file the
// image copies, and removes the files of other versions there. The image
// never downloads the terms: the Store keeps a version's name while it edits
// a draft, so only the committed file still matches the lock's SHA-256.
func writeTermsFile(dir string, pin *extension.TermsPin, raw []byte) error {
	old, err := filepath.Glob(filepath.Join(dir, "store-terms-*.json"))
	if err != nil {
		return err
	}
	for _, f := range old {
		if pin != nil && filepath.Base(f) == pin.FileName() {
			continue
		}
		if err := os.Remove(f); err != nil {
			return err
		}
	}
	if pin == nil {
		return nil
	}
	return os.WriteFile(filepath.Join(dir, pin.FileName()), raw, 0o644)
}

func runIntegrationsVerify(args []string, stdout io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("verify takes one folder\n\n%s", integrationsUsage)
	}
	trusted, err := extsign.ParseTrustedKeys(extension.BuiltinTrustedKeys)
	if err != nil {
		return err
	}
	if err := extension.NewService(nil, nil, nil, nil).WithTrustedKeys(trusted).VerifyPinned(args[0]); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "pinned zips: signed by the Store and marked pre-installed")
	return err
}

// errChecksFailed makes `integrations check` exit 1 after its counts.
var errChecksFailed = errors.New("some checks failed")

func runIntegrationsCheck(ctx context.Context, cfg config.Config, args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("integrations check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	live := fs.Bool("live", false, "also call each key's vendor")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w\n\n%s", err, integrationsUsage)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q\n\n%s", fs.Arg(0), integrationsUsage)
	}
	enc, err := secrets.NewEncryptor(cfg.AISecretsKey)
	if err != nil {
		return fmt.Errorf("AI_SECRETS_KEY: %w", err)
	}
	pool, err := database.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer pool.Close()
	if err := database.VerifyMigrated(ctx, pool); err != nil {
		return fmt.Errorf("the database is not migrated (run `server migrate` first): %w", err)
	}
	q := db.New(pool)
	var rt *extension.Runtime
	if *live {
		// Integrations from the Store are checked as the server runs them:
		// not at all while its Store access has stopped.
		rt = extension.NewRuntime(nil, nil).WithStoreGate(appstore.NewService(q, enc, appStoreConfig(cfg)).StoreGate)
	}
	storage := file.NewStorage(cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3Bucket)
	res, err := extension.NewService(q, storage, enc, rt).CheckEngines(ctx, *live)
	if err != nil {
		return err
	}
	printEngineCheck(stdout, res, *live)
	if !res.OK() {
		return errChecksFailed
	}
	return nil
}

func printEngineCheck(w io.Writer, res extension.EngineCheck, live bool) {
	fmt.Fprintf(w, "organizations with engines: %d\n", res.Organizations)
	section := func(title, unit string, rows []extension.ProviderCheck) {
		fmt.Fprintf(w, "%s:\n", title)
		if len(rows) == 0 {
			fmt.Fprintln(w, "  none")
		}
		for _, p := range rows {
			parts := []string{fmt.Sprintf("%d %s", p.Engines, unit)}
			if live {
				parts = append(parts, fmt.Sprintf("%d keys called", p.Keys))
			}
			checks := make([]string, 0, len(p.Failed))
			for name, n := range p.Failed {
				if n > 0 {
					checks = append(checks, fmt.Sprintf("%s %d", name, n))
				}
			}
			sort.Strings(checks)
			fmt.Fprintf(w, "  %s: %s\n", p.Provider, strings.Join(append(parts, checks...), ", "))
		}
	}
	section("MT engines", "engines", res.MT)
	section("AI engine rows", "rows", res.AI)
	if len(res.Failures) > 0 {
		fmt.Fprintln(w, "failed calls:")
	}
	for _, f := range res.Failures {
		fmt.Fprintf(w, "  organization %d, %s, %s: %s\n", f.TenantID, f.Engine, f.Function, f.Kind)
	}
	if res.OK() {
		fmt.Fprintln(w, "result: every check passed")
	} else {
		fmt.Fprintln(w, "result: some checks failed")
	}
}

// installPreinstalled runs after the schema migration: it installs the
// integrations pinned in the image. A failure fails `server migrate`, which
// stops the deploy.
func installPreinstalled(ctx context.Context, cfg config.Config, q db.Querier, stdout io.Writer) error {
	entries, err := extension.ReadLock(cfg.ExtensionPreinstalledDir)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(stdout, "pre-installed integrations: none pinned")
		return nil
	}
	trusted, err := extension.TrustedKeys(cfg.ExtensionTrustedKeys)
	if err != nil {
		return fmt.Errorf("EXTENSION_TRUSTED_KEYS: %w", err)
	}
	storage := file.NewStorage(cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3Bucket)
	if err := storage.EnsureBucket(ctx); err != nil {
		return fmt.Errorf("storage bucket: %w", err)
	}
	installed, err := extension.NewService(q, storage, nil, nil).WithTrustedKeys(trusted).
		InstallPreinstalled(ctx, cfg.ExtensionPreinstalledDir)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "pre-installed integrations: %d pinned, %d installed now", len(entries), len(installed))
	if len(installed) > 0 {
		fmt.Fprintf(stdout, " (%s)", strings.Join(installed, ", "))
	}
	fmt.Fprintln(stdout)
	return nil
}

// checkEngineIntegrations refuses while an MT engine in use names a
// pre-installed provider whose integration this server has not installed:
// every job on that engine would fail. An organization's own ("ext:")
// integrations are not checked. `server migrate` refuses on it; server
// start only logs it.
func checkEngineIntegrations(ctx context.Context, q db.Querier) error {
	// The mock is left out: only dev and test servers install it, while
	// staging has mock rows too.
	missing, err := q.ListMTProvidersNotInstalled(ctx, []string{ai.ProviderDeepL, ai.ProviderGoogle})
	if err != nil {
		return fmt.Errorf("check the MT engines' integrations: %w", err)
	}
	if len(missing) > 0 {
		return fmt.Errorf("MT engines use integrations this server has not installed: %s. "+
			"Pin them in the image's integrations.lock and run `server migrate` to install them", strings.Join(missing, ", "))
	}
	return nil
}
