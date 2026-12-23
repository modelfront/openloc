package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
	"openloc/internal/ai"
	"openloc/internal/aisetup"
	"openloc/internal/aiusage"
	"openloc/internal/analysis"
	"openloc/internal/api"
	"openloc/internal/appstore"
	"openloc/internal/attachbatch"
	"openloc/internal/auth"
	"openloc/internal/chat"
	"openloc/internal/cms"
	"openloc/internal/config"
	"openloc/internal/dashboarddefaults"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/demoorg"
	"openloc/internal/docseo"
	"openloc/internal/errtrack"
	"openloc/internal/extension"
	"openloc/internal/featureuse"
	"openloc/internal/file"
	"openloc/internal/hold"
	"openloc/internal/httputil"
	"openloc/internal/job"
	"openloc/internal/llmdebug"
	"openloc/internal/logging"
	"openloc/internal/machineonly"
	"openloc/internal/mt"
	notif "openloc/internal/notification"
	"openloc/internal/parser"
	"openloc/internal/pglisten"
	"openloc/internal/pipeline"
	"openloc/internal/portal"
	"openloc/internal/portalhost"
	"openloc/internal/projectdelete"
	"openloc/internal/promexport"
	"openloc/internal/secrets"
	"openloc/internal/tenantdelete"
	"openloc/internal/testorg"
	"openloc/internal/tracker"
	"openloc/internal/translationmemory"
	"openloc/internal/trialcredit"
	"openloc/internal/vendoraccess"
	"openloc/internal/vendoridle"
	"openloc/internal/wordseg"
	"openloc/internal/worker"
	"openloc/internal/workflow"
)

// fatal reports an unrecoverable STARTUP failure and exits non-zero.
//
// Use it instead of log.Fatalf, which exits immediately: notice delivery is
// async, so without an explicit flush the report is dropped on the way out. A
// pod that crash-loops without reporting why is the worst case to debug.
//
// Shutdown failures deliberately do NOT come through here — see the end of
// main(). They are not startup failures and must not dilute this alert.
func fatal(ctx context.Context, err error, msg, action string) {
	logging.Error(ctx, err, msg, action)
	errtrack.Capture(ctx, err, errtrack.CaptureOptions{
		Class:     errtrack.ClassStartupFailure,
		Message:   msg,
		Subsystem: "startup",
		Event:     action,
	})
	errtrack.Flush()
	os.Exit(1)
}

func main() {
	// `server <command>` (migrate, create-org) runs one task and exits.
	if handled, code := runCommand(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}

	cfg := config.Load()
	extension.ConfigureSandboxes(cfg.ExtensionSandboxesPerOrg, cfg.ExtensionMaxSandboxes)
	extension.ConfigureCustom(extension.CustomSettings{DevMode: cfg.ExtensionDevMode == "on"})

	// Observability first, so every later failure — including the ones that
	// abort startup below — is structured and reported.
	logging.Init(logging.Options{
		ECS:         logging.ECSEnabled(cfg.ECSLogging),
		Version:     cfg.Revision,
		Environment: cfg.Environment,
	})
	// The reports are flushed by fatal on a failed start, and by the shutdown
	// sequence, within its budget, on the way out.
	flushNotices := errtrack.Init(errtrack.Options{
		APIKey:      cfg.HoneybadgerAPIKey,
		Environment: cfg.Environment,
		Revision:    cfg.Revision,
	})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := cfg.Validate(); err != nil {
		fatal(ctx, err, "invalid configuration", "startup-config-invalid")
	}
	hostingInstances, err := cfg.HostingInstances()
	if err != nil {
		fatal(ctx, err, "invalid configuration", "startup-config-invalid")
	}

	// QA and the glossary lookup need the word segmenter for Chinese, Japanese
	// and Thai text; a server without a working one would match terms wrongly.
	if err := wordseg.Init(); err != nil {
		fatal(ctx, err, "word segmenter failed its self-test", "startup-wordseg-failed")
	}

	// One honest line on which piece is missing when reporting is off.
	switch {
	case cfg.HoneybadgerAPIKey != "":
		logging.Info(ctx, "Honeybadger error reporting enabled", "startup-errtrack-on")
	case !cfg.HoneybadgerEnabled:
		logging.Info(ctx, "Honeybadger error reporting disabled (HONEYBADGER_ENABLED is not true)", "startup-errtrack-off")
	default:
		logging.Info(ctx, "Honeybadger error reporting disabled (HONEYBADGER_API_KEY is not set)", "startup-errtrack-off")
	}

	pool, err := database.NewWithMaxConns(ctx, cfg.DatabaseURL, int32(cfg.DatabaseMaxConns))
	if err != nil {
		fatal(ctx, err, "failed to connect to database", "startup-db-connect")
	}
	logging.Info(ctx, "connected to database", "startup-db-connected")

	// Verify DB schema before starting — refuse to serve traffic with missing tables.
	// This prevents the silent failure where migrations are recorded but didn't apply.
	if err := database.VerifySchema(ctx, pool); err != nil {
		fatal(ctx, err, "schema verification failed", "startup-schema-invalid")
	}
	// A binary deployed before its migrations ran would pass the table check
	// and fail on the first query that names a new column.
	if err := database.VerifyMigrated(ctx, pool); err != nil {
		fatal(ctx, err, "database is behind this binary", "startup-migrations-pending")
	}
	logging.Info(ctx, "schema verified — all required tables present, no pending migrations", "startup-schema-ok")

	queries := db.New(pool)

	// The integrations the image pins must be installed: `server migrate`
	// installs them before the rollout.
	preinstalled := extension.NewService(queries, nil, nil, nil)
	if err := preinstalled.CheckPreinstalled(ctx, cfg.ExtensionPreinstalledDir); err != nil {
		fatal(ctx, err, "a pre-installed integration this image pins is not installed", "startup-preinstalled-missing")
	}
	// AI translation and review run on the pre-installed integrations; an
	// engine whose integration is missing fails every call, so say so here.
	for _, p := range ai.KnownProviders {
		if !ai.IsLLMProvider(p) {
			continue
		}
		if _, err := preinstalled.GetServerExtension(ctx, p); err != nil {
			logging.Error(ctx, err, "an AI integration is not installed; its engines fail", "startup-ai-integration-missing", logging.Provider(p))
		}
	}
	// Not fatal: one organization's engine row must not stop the server for
	// every organization. Its jobs fail with the reason and send a notice
	// (worker.userFacing); `server migrate` refuses the deploy.
	if err := checkEngineIntegrations(ctx, queries); err != nil {
		logging.Error(ctx, err, "an MT engine's integration is not installed", "startup-engine-integration-missing")
	}

	// Vendor orgs made before vendor orgs had dashboards get their defaults.
	// Not fatal: the server serves without them, and the next start retries.
	if n, err := dashboarddefaults.BackfillVendorOrgs(ctx, pool, queries); err != nil {
		logging.Error(ctx, err, "installing vendor dashboards failed", "startup-vendor-dashboards-failed")
	} else if n > 0 {
		logging.Info(ctx, "installed default dashboards in vendor orgs", "startup-vendor-dashboards", logging.Count(n))
	}

	storage := file.NewStorage(cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3Bucket)
	if err := storage.EnsureBucket(ctx); err != nil {
		log.Printf("Warning: could not ensure S3 bucket: %v", err)
	}

	parser.SidecarURL = cfg.ParserSidecarURL
	log.Printf("Parser sidecar URL: %s", cfg.ParserSidecarURL)

	// --- Async worker (asynq) ---
	redisOpt := asynq.RedisClientOpt{Addr: cfg.RedisAddr}

	asynqClient := asynq.NewClient(redisOpt)
	defer asynqClient.Close()

	enqueuer := worker.NewEnqueuer(asynqClient, queries, cfg.AsynqQueue)
	// A run started from a request hands its rest to this queue when the
	// plan's allowance of the day is used.
	var _ job.NextDayRunner = enqueuer
	tmSearch, tmIndex := newTMSearch(ctx, cfg, pool, enqueuer)

	// Persisted LLM call log: on in production when LLM_DEBUG_PERSIST is set,
	// and by default on a DEV_AUTO_LOGIN server. Both replicas write to the one
	// shared bucket; the pod name in each object key keeps them from
	// overwriting each other. Each org keeps its last LLM_DEBUG_KEEP_CALLS calls.
	var llmDebugStore *llmdebug.Store
	var llmDebugPruner *llmdebug.Pruner
	var llmDebugReader llmdebug.Log
	if cfg.LLMDebugPersist {
		llmDebugStore = llmdebug.NewStore(storage, llmdebug.StoreOpts{
			FlushInterval: time.Duration(cfg.LLMDebugFlushSeconds) * time.Second,
		})
		llmDebugReader = llmdebug.NewReader(storage, llmdebug.DefaultKeyPrefix, cfg.LLMDebugKeepCalls)
		llmDebugPruner = llmdebug.NewPruner(storage, llmdebug.PrunerOpts{
			Keep: cfg.LLMDebugKeepCalls,
			Live: queries.ListLiveTenantIDsIn,
		})
		logging.Info(ctx, "llm call log persistence on", "llm-debug-persist-on",
			logging.Label("prefix", llmdebug.DefaultKeyPrefix),
			logging.Debugf("flush_seconds", cfg.LLMDebugFlushSeconds),
			logging.Debugf("keep_calls", cfg.LLMDebugKeepCalls))
	}

	// Dev server without persistence: an in-memory ring, lost on restart.
	// Kept as a concrete *Ring; only assigned into interface fields when non-nil.
	var llmDebugRing *llmdebug.Ring
	if cfg.DevAutoLogin && !cfg.LLMDebugPersist {
		llmDebugRing = llmdebug.NewRing(200)
	}

	// One Recorder for the capture sites. Multi handles the nil cases (a typed
	// nil in an interface is non-nil and would defeat the recorder==nil fast
	// path) and, when both are configured, records to both rather than silently
	// leaving the dev viewer empty.
	llmDebugRecorder := llmdebug.Multi(llmDebugRing, llmDebugStore)

	// Whether capture is wired on the worker's integrations runtime, which
	// runs QE+APE.
	log.Printf("[worker] pipeline llm debug capture: %v", llmDebugRecorder != nil)
	// The worker runs AI translation, QE+APE, MT and content connector
	// syncs, which call integrations; nil when the AI secrets key is unusable,
	// which leaves AI and MT engines unable to translate.
	//
	// Per-tenant LLM model catalog. Fills on demand and is kept fresh by a
	// ticker (started below) that only re-reads what is actually being used.
	// An unreadable AI_SECRETS_KEY means no stored key can be decrypted at
	// all, so the catalog stays empty rather than the process failing to
	// start.
	var extSvc *extension.Service
	var extEnc *secrets.Encryptor
	extRuntime := extension.NewRuntime(nil, llmDebugRecorder)
	var aiEngines ai.Engines
	aiCatalog := ai.NewCatalog(nil, nil, cfg.AIModelListLimit)
	enc, aiKeyErr := secrets.NewEncryptor(cfg.AISecretsKey)
	if aiKeyErr == nil {
		extEnc = enc
		extSvc = extension.NewService(queries, storage, enc, extRuntime)
		aiEngines = extSvc
		aiCatalog = ai.NewCatalog(extSvc, ai.NewDBKeyLoader(queries, enc), cfg.AIModelListLimit).
			WithKeyStatus(queries)
	}
	// The worker's AI calls check the AI keys' monthly token limits; its
	// warnings go out once the notifications are built, below.
	workerKeyLimits := aiusage.NewLimiter(queries, nil)

	extTrustedKeys, err := extension.TrustedKeys(cfg.ExtensionTrustedKeys)
	if err != nil {
		fatal(ctx, err, "EXTENSION_TRUSTED_KEYS is invalid", "startup-config-invalid")
	}
	// The Store connection: its daily report renews the instance key and
	// brings the current versions of pre-installed integrations.
	appStoreCfg := appStoreConfig(cfg)
	appStoreCfg.StoreKeys = extTrustedKeys
	appStore := appstore.NewService(queries, extEnc, appStoreCfg)
	appStore.Announce(ctx)
	appStore.SetTaskQueue(enqueuer, pool)
	// A trial past its delete date closes like any organization delete:
	// with its people's accounts, platform admins' aside.
	appStore.SetOrgCloser(tenantdelete.NewCloser(pool, cfg.PlatformAdminEmails))
	// The credit runs the Assistant here and AI engines in both processes.
	trialCredit := trialcredit.New(ctx, queries, cfg.TrialAICredit, appStore.Shared)
	// The organizations' feature use for the Store report: always on a
	// server the Store shares, else while the feature use setting is on.
	featureUse := featureuse.New(queries, appStore.CountsFeatureUse, appStore.SharedNow)
	featureUse.Start()
	// Pipeline service used by both the worker and synchronous handlers
	pipelineSvc := newWorkerPipeline(queries, pool, storage, appStore, featureUse).SetTMSearch(tmSearch, tmIndex)
	// AI-as-MT: the worker runs Apply MT jobs, so its pipeline needs
	// the LLM translator + secret decryptor to resolve AI engines of type 'mt'.
	// ConfigureAI is shared with the HTTP router (internal/api).
	if _, err := pipelineSvc.ConfigureAI(cfg.AISecretsKey, aiEngines, aiCatalog, workerKeyLimits, trialCredit); err != nil {
		log.Printf("AI-as-MT disabled: %v", err)
	} else {
		pipelineSvc.SetExtensions(extSvc).SetMTIntegrations(mt.FromExtensions(extSvc))
	}
	extRuntime.WithStoreGate(appStore.StoreGate)
	if cfg.ExtensionUpdates == "on" {
		appStore.WithPreinstalledUpdates(extension.NewService(queries, storage, nil, nil).WithTrustedKeys(extTrustedKeys),
			cfg.ExtensionPreinstalledDir)
	}
	// Decides the undecided Store marks from the zips, at start and every
	// hour: install decides the mark, so a pass usually reads nothing.
	go func() {
		defer errtrack.Monitor(ctx, "startup", "extension-store-mark")
		marks := extension.NewService(queries, storage, nil, nil).WithTrustedKeys(extTrustedKeys)
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			if _, err := marks.MarkStoreSigned(ctx); err != nil {
				logging.Error(ctx, err, "Marking integrations from the Store failed", "extension-store-mark-failed")
				errtrack.Capture(ctx, err, errtrack.CaptureOptions{
					Class: errtrack.ClassStateWriteFailed, Message: "Marking integrations from the Store failed",
					Subsystem: "extension", Event: "extension-store-mark-failed",
				})
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	hosts := portalhost.New(cfg.BaseURL, cfg.PortalHost)
	// The issue tracker, reached with the Store's instance key.
	trackerSvc := tracker.NewService(queries, appStore, cfg.TrackerURL, hosts,
		tracker.DeriveVerificationKey([]byte(cfg.JWTSecret))).WithTeamView(cfg.TrackerTeamView)

	// Consume ONLY this deployment's queue. Producer and consumer both go
	// through worker.QueueOrDefault so they cannot disagree — publishing to a
	// queue nobody consumes would be a silent backlog.
	taskQueue := worker.QueueOrDefault(cfg.AsynqQueue)
	// Three pools (worker.ServerSpecs): long tasks, content-connector
	// deliveries, and everything else on the deployment's queue (+ "default"
	// at low priority, so tasks from un-namespaced producers are not orphaned
	// at "queued").
	var asynqServers []*asynq.Server
	for _, spec := range worker.ServerSpecs(taskQueue, cfg.WorkerConcurrency, cfg.WorkerLongConcurrency, cfg.WorkerConnectorConcurrency) {
		logging.Info(ctx, "asynq pool configured", "startup-asynq-pool",
			logging.Label("pool", spec.Name), logging.Label("queues", fmt.Sprint(spec.Queues)), logging.Count(spec.Concurrency))
		asynqServers = append(asynqServers, asynq.NewServer(redisOpt, asynq.Config{
			Queues:          spec.Queues,
			Concurrency:     spec.Concurrency,
			LogLevel:        asynq.WarnLevel,
			ShutdownTimeout: asynqShutdownTimeout,
			// A task waiting for a busy resource is retried without using
			// one of its attempts.
			IsFailure:      worker.IsFailure,
			RetryDelayFunc: worker.RetryDelay,
			// Report terminal task failures. Transient retries are logged
			// only — see internal/worker/observability.go for why.
			ErrorHandler: worker.ErrorHandler(queries),
		}))
	}
	// Notification service — created BEFORE mux setup because the
	// notification.ScheduledHandler also registers on the same mux.
	//
	// Email via SMTP or Gmail when configured; otherwise a console sender logs
	// emails (dev). An init failure logs and falls back to console rather than
	// stopping the server.
	emailSender, emailDesc, err := notif.NewSender(ctx, notif.EmailConfig{
		From:            cfg.NotificationEmail,
		SMTPHost:        cfg.SMTPHost,
		SMTPPort:        cfg.SMTPPort,
		SMTPUsername:    cfg.SMTPUsername,
		SMTPPassword:    cfg.SMTPPassword,
		SMTPTLS:         cfg.SMTPTLS,
		GmailClientID:   cfg.NotificationServiceClientID,
		GmailPrivateKey: cfg.NotificationServicePrivateKey,
	})
	if err != nil {
		logging.Error(ctx, err, "📧 Email sender init failed — using console sender, no email is sent", "startup-email-sender-failed")
		emailSender = &notif.ConsoleSender{}
	} else {
		logging.Info(ctx, "📧 "+emailDesc, "startup-email-sender")
	}
	// Dev only: record sent emails so E2E tests can follow invite and reset
	// links (GET /api/dev/outbox). The emails hold live tokens, so the outbox
	// shares the DEV_AUTO_LOGIN gate.
	var devOutbox *notif.Outbox
	if cfg.DevAutoLogin {
		devOutbox = notif.NewOutbox(200)
		emailSender = &notif.RecordingSender{Next: emailSender, Outbox: devOutbox}
	}
	// The broker lets Service.Send publish to live SSE subscribers on every
	// replica, in addition to writing the in-app row: notices travel by
	// Postgres NOTIFY, and the process's one listen connection (pgListener,
	// started below) receives them. The listener stops with the signal; the
	// shutdown closes the broker after the workers and handlers have
	// drained, so what they published still goes out.
	notifBroker := notif.NewPGBroker(pool)
	pgListener := pglisten.New()
	notifBroker.ListenOn(pgListener)
	startTMSearch(ctx, tmIndex, enqueuer, pgListener)
	notifService := notif.NewServiceWithBroker(queries, emailSender, notifBroker, hosts)
	workerKeyLimits.SetWarner(ai.NewKeyLimitWarner(queries, notifService))
	// Tells a portal request's customer once it is finished: from the worker,
	// and from the sweep of sends that never closed.
	portalNotifier := portal.NewNotifier(queries, notifService.Send)

	// Saved analyses worker. Attached to
	// the asynq worker handler so TaskAnalysis tasks (enqueued by the POST
	// handler) get computed in-process. Stateless service; one instance.
	analysisSvc := analysis.NewService(queries, pipeline.NewPgxTxRunner(pool))
	// WithAIStepEnqueuer: let a finished pre-translation pipeline chain
	// the QE+APE /predict run, instead of racing MT with a parallel upload-time
	// enqueue.
	// WithWorkflow: an `ai` step completes itself after its
	// QE+APE run and hands the job to the next step.
	// The workflow service also builds filtered views and moves their files
	// on (closing those it finishes, through the job service).
	workerWorkflow := workflow.NewService(queries, pipeline.NewPgxTxRunner(pool), workflow.AsyncNotifier(notifService.Send)).WithAIStep(enqueuer)
	workerWorkflow.WithViews(enqueuer, job.NewViewCloser(queries, pool, pipelineSvc, portalNotifier))
	workerHandler := worker.NewHandler(pipelineSvc, queries).
		WithAnalysisService(analysisSvc).
		WithAIStepEnqueuer(enqueuer).
		WithAnalysisEnqueuer(enqueuer).
		WithFailureNotifier(notifService).
		WithSettledNotifier(portalNotifier).
		WithTenantLimit(cfg.WorkerLongConcurrency, cfg.WorkerLongTenantLimit).
		WithWorkflow(workerWorkflow, pool)
	scheduledHandler := notif.NewScheduledHandler(queries, notifService)
	mux := asynq.NewServeMux()
	mux.Use(worker.FailureSeries)
	workerHandler.RegisterHandlers(mux)
	workerWorkflow.RegisterViewHandlers(mux)
	tmIndex.RegisterHandlers(mux)
	// Notification-scheduled tasks: hourly deadline scan.
	// Producer is the asynq.Scheduler started below (env-gated).
	scheduledHandler.RegisterHandlers(mux)
	// Hourly retention sweep for the persisted LLM call log. Only registered
	// when persistence is on; the producer below is scheduler-gated.
	if llmDebugPruner != nil {
		llmDebugPruner.RegisterHandlers(mux)
	}
	appStore.RegisterHandlers(mux)
	// The shared demo organization: built or refreshed now,
	// in the background so a slow build never holds up serving, and daily from
	// the scheduler below. A failure is logged and waits for the next run.
	var demoRefresher *demoorg.Refresher
	if cfg.DemoOrg {
		demoRefresher = demoorg.NewRefresher(pool)
		demoRefresher.RegisterHandlers(mux)
		go func() {
			defer errtrack.Monitor(ctx, "startup", "demo-org-refresh")
			if err := demoRefresher.Refresh(ctx); err != nil {
				return // Refresh logged it
			}
		}()
	}

	// Hourly purge of expired assistant uploads and of the blobs of deleted
	// upload rows.
	uploadPurger := chat.NewUploadPurger(queries, storage)
	uploadPurger.RegisterHandlers(mux)

	// The issue tracker's sync: membership changes out, reporter events in.
	tracker.NewSyncer(trackerSvc, notifService, tracker.NewPoolLocker(pool)).RegisterHandlers(mux)
	promexport.Register(tracker.NewCollector(queries))
	worker.RegisterRetired(mux)

	// Documents the worker adds to projects: a file whose tasks enter a
	// vendor's queue tells the vendor.
	workerFiles := file.NewWiredHandler(queries, pool, storage, enqueuer, workflow.AsyncNotifier(notifService.Send))
	workerFiles.SetPlanLimits(appStore)
	// Content connectors: syncs, deliveries and their sweep.
	if extSvc != nil {
		cms.New(cms.Deps{
			Queries: queries, Pool: pool, Encryptor: extEnc, Extensions: extSvc,
			Files:  workerFiles,
			Limits: appStore,
			Export: pipelineSvc,
			Queue:  enqueuer, BaseURL: cfg.BaseURL,
			SignInClients: cfg.IntegrationSignInClients,
		}).RegisterHandlers(mux)
	}
	// Sweep of expired segment holds.
	hold.NewSweeper(queries).RegisterHandlers(mux)
	// Sweep of sign-ups whose code expired: they hold a stranger's address.
	auth.NewSignupSweeper(queries).RegisterHandlers(mux)
	worker.NewWaitSweeper(pool, queries, appStore, enqueuer).RegisterHandlers(mux)
	// Sweep of TMX imports whose process died.
	translationmemory.NewImportSweeper(queries).RegisterHandlers(mux)
	// Sweep of portal sends whose process died, so their requests still notify.
	portal.NewSendSweeper(queries, portalNotifier).RegisterHandlers(mux)
	translationmemory.NewPendingSweeper(queries).RegisterHandlers(mux)
	// Background deletes of closed organizations, and their sweep.
	tenantdelete.New(pool, enqueuer, cfg.PlatformAdminEmails).WithStore(storage).RegisterHandlers(mux)
	// Background purges of deleted projects, and their sweep.
	projectdelete.New(pool, enqueuer).WithStore(storage).RegisterHandlers(mux)
	// Batches of assistant attachments added to a project, and their sweep.
	attachbatch.New(pool, workerFiles, storage, enqueuer).RegisterHandlers(mux)
	// Vendor org memberships nobody uses: warned, then disabled. A server that
	// cannot email the warning disables nobody.
	var idleSender vendoridle.EmailSender
	if notif.Delivers(emailSender) {
		idleSender = emailSender
		// Trial and delete emails to the organizations of a server we host
		// and share; without them no organization is deleted.
		appStore.SetMailer(emailSender)
	} else {
		logging.Info(ctx, "no email sender: vendor members are not warned or disabled for disuse", "startup-vendor-idle-off")
	}
	vendoridle.New(pool, queries, idleSender, cfg.BaseURL).RegisterHandlers(mux)
	testorg.New(queries).RegisterHandlers(mux)
	aisetup.NewService(queries, pool, aiCatalog, trialCredit).RegisterHandlers(mux)
	promexport.Register(aisetup.NewCollector(queries))
	if cfg.DeleteMachineOnlyProjects {
		machineonly.New(queries).RegisterHandlers(mux)
	}
	// Vendor orgs and vendor members whose hold has ended are disabled.
	vendoraccess.NewHoldSweeper(pool, queries).RegisterHandlers(mux)

	for _, srv := range asynqServers {
		go func() {
			// asynq recovers panics inside task handlers, but not one raised by
			// Start itself. Same gap as every other bare goroutine.
			defer errtrack.Monitor(ctx, "startup", "asynq-server")
			if err := srv.Start(mux); err != nil {
				fatal(ctx, err, "asynq server error", "startup-asynq-failed")
			}
		}()
	}
	logging.Info(ctx, "asynq workers started", "startup-asynq-started", logging.Count(len(asynqServers)))

	// Periodic scheduler — env-gated. In multi-replica prod, set
	// RUN_SCHEDULER=false on all but ONE replica (asynq's Scheduler doesn't
	// dedup periodic enqueues across processes; running it everywhere fans
	// out the hourly task N times, which the SQL dedup window catches but
	// is wasteful + confusing in logs).
	//
	// The scheduler also runs when only the debug-log retention sweep needs it:
	// staging sets RUN_SCHEDULER=false because the DEADLINE SCAN sends real
	// emails, while the 1-day retention window is the data-protection control
	// and must still run there.
	// Retention is not an email concern. The daily demo-organization refresh
	// and the hourly assistant-upload purge need the scheduler for the same
	// reason, so the scheduler always runs; RUN_SCHEDULER gates only the
	// deadline scan.
	asynqScheduler := asynq.NewScheduler(redisOpt, &asynq.SchedulerOpts{
		LogLevel: asynq.WarnLevel,
	})
	if cfg.RunScheduler {
		// @hourly = at the top of every hour. The SQL query (24h window
		// minus 20h dedup) tolerates the cadence comfortably.
		//
		// asynq.Unique(time.Hour) is the belt-and-suspenders for the
		// multi-replica concern in the comment above: even if RUN_SCHEDULER
		// is mistakenly true on >1 replica (rolling deploy, ops misconfig),
		// asynq itself rejects the second Enqueue with the same uniqueness
		// key (task type + payload + queue). Within the 1-hour TTL only one
		// task actually lands in Redis, so workers don't double-process and
		// users don't get duplicate emails. Without this, the SQL dedup
		// only saves the SECOND firing — the first concurrent pair still
		// races (both queries see "no recent notification" before either
		// inserts).
		if _, err := asynqScheduler.Register(
			"@hourly",
			notif.NewDeadlineCheckTask(),
			asynq.Queue(taskQueue),
			asynq.Unique(time.Hour),
		); err != nil {
			fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
		}
	}

	// Hourly LLM call log retention sweep — registered whenever
	// persistence is on, INDEPENDENT of RUN_SCHEDULER. Hourly so a busy org's
	// folder never grows far past its kept calls. Unique for the hour so
	// multiple replicas (or a restart) can't fire two sweeps; harmless if they
	// did, since deleting an already-deleted key is a no-op.
	if llmDebugPruner != nil {
		if _, err := asynqScheduler.Register(
			"@hourly",
			llmdebug.NewPruneTask(),
			asynq.Queue(taskQueue),
			asynq.Unique(time.Hour),
		); err != nil {
			fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
		}
		logging.Info(ctx, "llm call log retention sweep scheduled hourly", "llm-debug-prune-scheduled")
	}

	// Daily Store report — independent of RUN_SCHEDULER. It runs at 01:00
	// UTC (SchedulerOpts.Location is unset, so the cron is UTC): the report
	// counts a day only once it has been over for an hour. Unique for the
	// day; a second report would only renew the key again. Ten retries on the
	// 1, 2, 4 ... minute delays try a failed report for about 17 hours; the
	// next day's task takes over after that.
	if _, err := asynqScheduler.Register("0 1 * * *", appstore.NewHeartbeatTask(),
		asynq.Queue(taskQueue), asynq.Unique(24*time.Hour), asynq.MaxRetry(10)); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}
	// Sign-ups that could not reach the Store ask again every 15 minutes, so
	// a short Store outage does not leave a new organization waiting.
	// Unique for the window, so several replicas enqueue one run; no retries,
	// the next run takes over.
	if _, err := asynqScheduler.Register("@every 15m", appstore.NewRetrySignupsTask(),
		asynq.Queue(taskQueue), asynq.Unique(15*time.Minute), asynq.MaxRetry(0)); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}
	// A server we host reports once at start, so it has a key from day one.
	if cfg.AppStoreInstanceID != "" {
		if err := enqueuer.EnqueueTask(appstore.NewHeartbeatTask(), asynq.Unique(time.Hour)); err != nil &&
			!errors.Is(err, asynq.ErrDuplicateTask) {
			logging.Warn(ctx, err, "Store first report not queued", "app-store-report-failed")
		}
	}

	// Daily demo organization refresh — independent of RUN_SCHEDULER, like the
	// retention sweep: it sends nothing. Unique for the day, and Ensure holds an
	// advisory lock, so several replicas still build once.
	if demoRefresher != nil {
		if _, err := asynqScheduler.Register(
			"@daily",
			demoorg.NewRefreshTask(),
			asynq.Queue(taskQueue),
			asynq.Unique(24*time.Hour),
		); err != nil {
			fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
		}
	}

	// Assistant uploads expire after 24 hours; an hourly sweep keeps an expired
	// blob at most an hour past its expiry. Unique for the hour, like the
	// deadline scan, so several replicas enqueue one sweep.
	if _, err := asynqScheduler.Register(
		"@hourly",
		chat.NewUploadPurgeTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(time.Hour),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// Content connectors: due scheduled syncs and finished jobs to push back.
	// Unique for the minute, so several replicas enqueue one sweep.
	if extSvc != nil {
		if _, err := asynqScheduler.Register(
			"@every 1m",
			cms.NewSweepTask(),
			asynq.Queue(taskQueue),
			asynq.Unique(time.Minute),
		); err != nil {
			fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
		}
		// Signed-in connections left idle: renew them before the vendor
		// drops their refresh token.
		if _, err := asynqScheduler.Register(
			"30 3 * * *",
			cms.NewSignInKeepAliveTask(),
			asynq.Queue(taskQueue),
			asynq.Unique(time.Hour),
			asynq.Timeout(time.Hour),
			asynq.MaxRetry(3),
		); err != nil {
			fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
		}
	}

	// Expired segment holds already block nothing; the sweep keeps the table
	// small. Unique for the window, so several replicas enqueue one sweep.
	if _, err := asynqScheduler.Register(
		"@every 15m",
		hold.NewSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(15*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// A waiting sign-up lives 15 minutes; the sweep deletes it once expired,
	// and wrong codes once the per-domain day is over.
	if _, err := asynqScheduler.Register(
		"@every 5m",
		auth.NewSignupSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(5*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// A run that waits for its plan's allowance goes back to the queue when
	// the plan has room: within 5 minutes of the new UTC day. Unique for the
	// window, so several replicas enqueue one sweep; no retries, the next run
	// is the retry.
	if _, err := asynqScheduler.Register(
		"@every 5m",
		worker.NewWaitSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(5*time.Minute),
		asynq.MaxRetry(0),
		asynq.Timeout(4*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	registerTMSearchSweep(ctx, asynqScheduler, taskQueue)

	// A TMX import runs in the process that received the file; one a restart or
	// a crash ended is marked failed. Unique for the window, like the hold sweep.
	if _, err := asynqScheduler.Register(
		"@every 15m",
		translationmemory.NewImportSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(15*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// A portal send runs in the process that received the files; one a
	// restart or a crash ended is closed, so its request can notify. Unique
	// for the window, like the import sweep.
	if _, err := asynqScheduler.Register(
		"@every 15m",
		portal.NewSendSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(15*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// Completed projects' pending TM entries that completion did not delete
	// (a large project, or a failed cleanup). Unique for the window, like the
	// import sweep.
	if _, err := asynqScheduler.Register(
		"@every 15m",
		translationmemory.NewPendingSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(15*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// Vendor org memberships unused for 83 days get a warning email, and at
	// 90 days are disabled. Hourly, so a missed run costs an hour, not a day;
	// unique for the window, so several replicas enqueue one sweep.
	if _, err := asynqScheduler.Register(
		"@every 1h",
		vendoridle.NewSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(time.Hour),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// A hold that has ended disables its vendor org or member. Every 5
	// minutes, so it lands within 5 minutes of the time set; unique for the
	// window, so several replicas enqueue one sweep. No retries and a timeout
	// under the window: the next run is the retry, and a failed run is
	// reported at once.
	if _, err := asynqScheduler.Register(
		"@every 5m",
		vendoraccess.NewHoldSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(5*time.Minute),
		asynq.MaxRetry(0),
		asynq.Timeout(4*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// Engines on the trial AI credit move to the organization's own key. Saving
	// the key does it at once, unless its vendor does not answer. No retries:
	// the next run is the retry.
	if _, err := asynqScheduler.Register(
		"@every 10m",
		aisetup.NewSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(10*time.Minute),
		asynq.MaxRetry(0),
		asynq.Timeout(9*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// The projects of test organizations go 60 days after their last change.
	// Daily, unique for the day, so several replicas enqueue one sweep.
	if _, err := asynqScheduler.Register(
		"@daily",
		testorg.NewSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(24*time.Hour),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// Machine-only projects go 30 days after their last change, only when
	// DELETE_MACHINE_ONLY_PROJECTS is on. Daily, unique for the day, so
	// several replicas enqueue one sweep.
	if cfg.DeleteMachineOnlyProjects {
		if _, err := asynqScheduler.Register(
			"@daily",
			machineonly.NewSweepTask(),
			asynq.Queue(taskQueue),
			asynq.Unique(24*time.Hour),
		); err != nil {
			fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
		}
	}

	// An organization delete whose task was lost or failed for good is queued
	// again. Unique for the window, so several replicas enqueue one sweep.
	if _, err := asynqScheduler.Register(
		"@every 15m",
		tenantdelete.NewSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(15*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// A deleted project whose purge task was lost or failed for good is queued
	// again. Unique for the window, so several replicas enqueue one sweep.
	if _, err := asynqScheduler.Register(
		"@every 15m",
		projectdelete.NewSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(15*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}
	// Attach batches whose run was lost are queued again; old ones are removed.
	// No retries and a timeout under the window: the next run is the retry,
	// and a failed run is reported at once.
	if _, err := asynqScheduler.Register(
		"@every 15m",
		attachbatch.NewSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(15*time.Minute),
		asynq.MaxRetry(0),
		asynq.Timeout(10*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}
	// Filtered views whose build was lost are marked failed, for their
	// managers to cancel; lost cancels and copy drops are queued again.
	if _, err := asynqScheduler.Register(
		"@every 15m",
		workflow.NewViewSweepTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(15*time.Minute),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// The issue tracker hears of membership changes and tells this server's
	// users of the team's answers within a minute; with no tracker the run
	// only drops the role changes the triggers write. Unique for the window, so
	// several replicas enqueue one run; no retries and a timeout under the
	// minute, so runs never pile up: the next minute's run is the retry.
	if _, err := asynqScheduler.Register(
		"@every 1m",
		tracker.NewSyncTask(),
		asynq.Queue(taskQueue),
		asynq.Unique(time.Minute),
		asynq.MaxRetry(0),
		asynq.Timeout(50*time.Second),
	); err != nil {
		fatal(ctx, err, "asynq scheduler register failed", "startup-scheduler-register-failed")
	}

	// Use Start() (non-blocking) — NOT Run(), which installs its own
	// SIGTERM/SIGINT handler and races with main's signal.NotifyContext
	// for shutdown ownership. Start() lets us call Shutdown() explicitly
	// in the teardown block below, the same pattern asynqServer uses.
	logging.Info(ctx, "starting asynq scheduler", "startup-scheduler-starting",
		logging.Label("deadline_scan", strconv.FormatBool(cfg.RunScheduler)),
		logging.Label("llm_debug_retention", strconv.FormatBool(llmDebugPruner != nil)),
		logging.Label("demo_organization", strconv.FormatBool(demoRefresher != nil)))
	if err := asynqScheduler.Start(); err != nil {
		fatal(ctx, err, "asynq scheduler start failed", "startup-scheduler-failed")
	}
	// Tell the handler whether it's the wired-up replica so /health/scheduler
	// can distinguish "scheduler off by config" from "scheduler on but
	// silent." Must happen after the gate above so the value is correct.
	scheduledHandler.SetEnabled(cfg.RunScheduler)

	if cfg.GoogleClientID != "" {
		log.Println("Google OAuth SSO enabled")
	}
	if cfg.MicrosoftClientID != "" {
		log.Println("Microsoft (Entra ID) SSO enabled")
	}
	if len(cfg.PlatformAdminEmails) > 0 {
		log.Printf("Platform operators configured: %d", len(cfg.PlatformAdminEmails))
	}
	logging.Info(ctx, "issue tracker configured", "startup-issue-tracker",
		logging.Label("tracker.on", strconv.FormatBool(trackerSvc.Configured())))
	if cfg.DevAutoLogin {
		log.Println("Dev auto-login enabled (DEV_AUTO_LOGIN=true)")
	}

	// Inspector for cancelling active asynq tasks on job delete, and for the
	// queue sizes on /metrics.
	asynqInspector := asynq.NewInspector(redisOpt)
	startMetrics(ctx, cfg.MetricsAddr, pool, queries, asynqClient, asynqInspector, storage)

	// draining is closed at the top of the shutdown sequence so long-lived SSE
	// handlers can end their streams. See the shutdown block at the end of main.
	draining := make(chan struct{})

	// Segment holds reach every replica's open editors at once: a trigger
	// notifies on commit and pgListener receives it.
	holdFeed := hold.NewFeed()
	holdFeed.ListenOn(pgListener)

	// The model catalog's refresher.
	if aiKeyErr != nil {
		logging.Warn(ctx, aiKeyErr, "AI model catalog disabled", "startup-ai-catalog-disabled")
	} else {
		refresher := ai.NewRefresher(aiCatalog,
			time.Duration(cfg.AIModelRefreshMinutes)*time.Minute, ai.DefaultIdleTTL)
		go func() {
			defer errtrack.Monitor(ctx, "startup", "ai-model-refresh")
			refresher.Run(ctx)
		}()
		logging.Info(ctx, fmt.Sprintf("AI model catalog: refreshing warm entries every %d min, %d models per vendor",
			cfg.AIModelRefreshMinutes, cfg.AIModelListLimit), "startup-ai-catalog-on")
	}
	// A key changed on another replica clears this replica's cached list too.
	aiCatalog.ListenOn(pgListener)
	go func() {
		defer errtrack.Monitor(ctx, "startup", "pg-listen")
		pgListener.Run(ctx, pool.Config().ConnConfig)
	}()

	// The documentation is embedded and parsed once. A malformed page is a
	// build-time mistake, so it fails startup rather than a user's request.
	docSet, action, err := loadDocs(cfg)
	if err != nil {
		fatal(ctx, err, "documentation failed to load", action)
	}
	// Not fatal: the server has to run for `make docs-screenshots` to take
	// them. The productdocs unit test is strict, so this never ships.
	if missing := docSet.docs.MissingScreenshots(); len(missing) > 0 {
		logging.Warn(ctx, nil, "user documentation references screenshots that are not in content/assets/ — run make docs-screenshots",
			"startup-docs-missing-screenshots", slog.Int("count", len(missing)), slog.Any("missing", missing))
	}

	router := api.NewRouter(api.Deps{
		TMSearch:                     tmSearch, // never nil: newTMSearch stops the start otherwise
		TMIndex:                      tmIndex,
		Docs:                         docSet.docs,
		APIDocs:                      docSet.apiDocs,
		APISpec:                      docSet.spec,
		DocPages:                     docSet.pages,
		Draining:                     draining,
		Queries:                      queries,
		DB:                           pool,
		Storage:                      storage,
		JWTSecret:                    cfg.JWTSecret,
		Enqueuer:                     enqueuer,
		TaskCanceller:                asynqInspector,
		GoogleClientID:               cfg.GoogleClientID,
		GoogleClientSecret:           cfg.GoogleClientSecret,
		MicrosoftClientID:            cfg.MicrosoftClientID,
		MicrosoftClientSecret:        cfg.MicrosoftClientSecret,
		SetupEnvFile:                 cfg.SetupEnvFile,
		BaseURL:                      cfg.BaseURL,
		PortalHost:                   cfg.PortalHost,
		DocsHost:                     cfg.DocsHost,
		DeveloperHost:                cfg.DeveloperHost,
		DeveloperHostAliases:         cfg.DeveloperHostAliases,
		DevAutoLogin:                 cfg.DevAutoLogin,
		OAuthRedirectBaseURL:         cfg.OAuthRedirectBaseURL,
		OAuthRelayDomain:             cfg.OAuthRelayDomain,
		OAuthRelayLabels:             cfg.OAuthRelayLabels,
		IntegrationSignInClients:     cfg.IntegrationSignInClients,
		OpenAIAppsChallenge:          cfg.OpenAIAppsChallenge,
		PlatformAdminEmails:          cfg.PlatformAdminEmails,
		Tracker:                      trackerSvc,
		DemoOrg:                      cfg.DemoOrg,
		PrebuildMCP:                  true,
		TrustedProxyHops:             cfg.TrustedProxyHops,
		NotificationService:          notifService,
		NotificationScheduledHandler: scheduledHandler,
		NotificationBroker:           notifBroker,
		HoldFeed:                     holdFeed,
		EmailSender:                  emailSender,
		DevOutbox:                    devOutbox,
		AISecretsKey:                 cfg.AISecretsKey,
		ExtensionTrustedKeys:         extTrustedKeys,
		AppStore:                     appStore,
		FeatureUse:                   featureUse,
		TrialCredit:                  trialCredit,
		StoreTermsHold:               true,
		AICatalog:                    aiCatalog,
		SpellcheckLTURL:              cfg.SpellcheckLTURL,
		LLMDebugRing:                 llmDebugRing,
		LLMDebugRecorder:             llmDebugRecorder,
		LLMDebugReader:               llmDebugReader,
		LLMDebugStats:                statsSource(llmDebugStore),
		Environment:                  cfg.Environment,
		Revision:                     cfg.Revision,
		HoneybadgerAPIKey:            cfg.HoneybadgerAPIKey,
		HostName:                     cfg.HostName,
		HostURL:                      cfg.HostURL,
		HostingRegion:                cfg.HostingRegion,
		HostingInstances:             hostingInstances,
		ReleaseVersion:               cfg.ReleaseVersion,
	})

	// Serve React SPA from STATIC_DIR in production (replaces Vite dev proxy).
	// API routes (/api/*, /health, /auth/*) take priority — this is a fallback.
	if cfg.StaticDir != "" {
		log.Printf("Serving static files from %s", cfg.StaticDir)
		addSPAHandler(router, cfg.StaticDir, docSet.pages)
	}

	srv := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: router,
	}

	go func() {
		// net/http recovers per-connection panics; a panic from ListenAndServe
		// itself would kill the process silently.
		defer errtrack.Monitor(ctx, "startup", "http-server")
		log.Printf("Starting server on :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fatal(ctx, err, "http server error", "startup-http-failed")
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down...")

	// Tell the long-lived SSE handlers to close FIRST.
	//
	// http.Server.Shutdown closes the listeners and then waits for every
	// connection to become idle; it never cancels request contexts, and Go's
	// docs put the onus on the caller to notify long-lived connections. The
	// notification stream is open for every logged-in user at all times and only
	// ends when the client disconnects, so without this signal Shutdown waits
	// out the whole grace period whenever one browser is open.
	close(draining)

	steps := shutdownSteps{
		stopWorkers: func() {
			asynqScheduler.Shutdown()
			var wg sync.WaitGroup
			for _, srv := range asynqServers {
				wg.Add(1)
				go func() {
					defer wg.Done()
					srv.Shutdown()
				}()
			}
			wg.Wait()
		},
		drainHTTP: func(ctx context.Context) error {
			err := srv.Shutdown(ctx)
			if err != nil {
				// NOT fatal(), and NOT StartupFailure.
				//
				// A StartupFailure means "a pod cannot come up" — the most urgent
				// thing this service reports — so shutdown timeouts must not dilute
				// it. This is still worth reporting: the streams close on
				// `draining`, so a timeout here means a handler is genuinely wedged
				// past its grace.
				logging.Error(context.Background(), err, "server shutdown did not complete", "shutdown-incomplete")
				errtrack.Capture(context.Background(), err, errtrack.CaptureOptions{
					Class:     errtrack.ClassShutdownFailure,
					Message:   "server shutdown did not complete in time",
					Subsystem: "shutdown",
					Event:     "shutdown-incomplete",
				})
			}
			return err
		},
		closeBroker:  notifBroker.Close,
		flushReports: flushNotices,
		closePool:    pool.Close,
		// After the HTTP drain, so the last requests' counts are in.
		flushFeatureUse: featureUse.Close,
	}
	if llmDebugStore != nil {
		// Flush buffered debug entries AFTER the worker has drained — the
		// pipeline records right up to the end, so closing earlier would
		// discard the last batch of exactly the run an operator is most likely
		// to be investigating.
		steps.flushLLMDebug = func(ctx context.Context) {
			if err := llmDebugStore.Close(ctx); err != nil {
				logging.Warn(context.Background(), err, "llm debug store: final flush did not complete", "shutdown-llm-debug-flush-incomplete")
			}
		}
	}
	// The exit stays 0 when the HTTP drain times out. Graceful shutdown ran
	// and in-flight work got its grace period; a non-zero exit makes
	// Kubernetes report the container's last state as Error on every deploy.
	if err := shutdown(serverShutdownLimits, steps); err != nil {
		return
	}
	log.Println("Server stopped")
}

// addSPAHandler mounts a catch-all handler that serves static files from dir.
// If the requested path matches a file on disk, it's served directly (JS, CSS, images).
// Otherwise, index.html is served to support client-side SPA routing. On a
// documentation host, index.html carries the page's title, meta tags and
// content, for readers that run no JavaScript; pages may be nil.
func addSPAHandler(r chi.Router, dir string, pages *docseo.Sites) {
	absDir, _ := filepath.Abs(dir)
	fileServer := http.FileServer(http.Dir(absDir))

	r.Get("/*", func(w http.ResponseWriter, r *http.Request) {
		reqPath := strings.TrimPrefix(r.URL.Path, "/")
		if site := pages.ForHost(httputil.RequestHost(r)); site != nil && filepath.Ext(reqPath) == "" {
			if serveDocPage(w, r, absDir, site) {
				return
			}
		}
		if reqPath == "" {
			reqPath = "index.html"
		}

		fullPath := filepath.Join(absDir, filepath.FromSlash(reqPath))
		if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
			setStaticCacheControl(w, reqPath)
			fileServer.ServeHTTP(w, r)
			return
		}

		// A request for a missing file WITH an extension is an asset request
		// (e.g. a content-hashed /assets/CATEditor-<hash>.js from a browser still
		// holding the pre-deploy index.html). Serving index.html for it returns
		// HTML under a .js URL → the browser MIME-rejects the ES module and the
		// CAT editor's lazy import fails ("Failed to fetch dynamically imported
		// module"). Return a clean 404 so the client fails fast and can reload
		// for the new bundle (see lazyWithReload / INC entry). Only extensionless
		// paths (client-side routes) get the index.html fallback below.
		if filepath.Ext(reqPath) != "" {
			http.NotFound(w, r)
			return
		}

		// SPA fallback: serve index.html for client-side routing
		indexPath := filepath.Join(absDir, "index.html")
		if _, err := fs.Stat(os.DirFS(absDir), "index.html"); err != nil {
			http.NotFound(w, r)
			return
		}
		setStaticCacheControl(w, "index.html")
		http.ServeFile(w, r, indexPath)
	})
}

// serveDocPage answers a documentation page with index.html filled in by
// docseo: 200 with the page, or 404 with the plain shell when no anonymous
// reader may see a page there. False when index.html cannot be read.
func serveDocPage(w http.ResponseWriter, r *http.Request, dir string, site *docseo.Site) bool {
	index, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		return false
	}
	status := http.StatusNotFound
	if page, ok := site.Page(r.URL.Path); ok {
		filled, err := docseo.Inject(index, page)
		if err != nil {
			logging.Error(r.Context(), err, "documentation page failed to render", "docs-page-render-failed")
			return false
		}
		index, status = filled, http.StatusOK
	}
	setStaticCacheControl(w, "index.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(index)
	return true
}

// setStaticCacheControl makes a deploy visible on the next navigation.
// Content-hashed bundles under /assets/ get a one-year immutable cache: a deploy
// changes the hash and thus the URL, so a stale entry is never requested again.
// Everything else — index.html above all, which names those hashes — must be
// revalidated every time. A browser serving a stale index.html would request
// bundle hashes that no longer exist on the freshly-deployed pod, which 404 (see
// the missing-asset branch above). no-cache still allows a cheap 304 via
// ETag/Last-Modified when nothing changed.
func setStaticCacheControl(w http.ResponseWriter, reqPath string) {
	if strings.HasPrefix(reqPath, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
}

// statsSource converts a possibly-nil *Store into a truly-nil interface — a
// typed nil would be non-nil and panic on the first Stats() call.
func statsSource(s *llmdebug.Store) llmdebug.StatsSource {
	if s == nil {
		return nil
	}
	return s
}

// appStoreConfig is the deployment's Store settings: the server's own
// credentials when it is a server we host.
func appStoreConfig(cfg config.Config) appstore.Config {
	var hosted *appstore.HostedCredentials
	if cfg.AppStoreInstanceID != "" {
		adminEmail := ""
		if len(cfg.PlatformAdminEmails) > 0 {
			adminEmail = cfg.PlatformAdminEmails[0]
		}
		hosted = &appstore.HostedCredentials{InstanceID: cfg.AppStoreInstanceID, Secret: cfg.AppStoreInstanceSecret,
			Company: cfg.AppStoreCompany, AdminEmail: adminEmail}
	}
	return appstore.Config{StoreURL: cfg.AppStoreURL, BaseURL: cfg.BaseURL, Revision: cfg.Revision, Hosted: hosted,
		PlatformAdmins: len(cfg.PlatformAdminEmails) > 0}
}
