package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

// Goose versions bracketing the AI key purpose migration.
const (
	verBeforeAIKeyPurpose = int64(20261112162725)
	verAIKeyPurpose       = int64(20261113120745)
)

// TestMigrationAIKeyPurpose verifies migration 20261113120745: each chat
// vendor's chat key (the chosen one, else the oldest) is copied to an
// assistant key on the same endpoint, engine keys stay as they were, other
// vendors get none; Down folds the copies back into the chat choice.
func TestMigrationAIKeyPurpose(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping migration data test (-short)")
	}
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}
	if err := goose.UpTo(sqldb, dir, verBeforeAIKeyPurpose); err != nil {
		t.Fatalf("up to the migration before key purpose: %v", err)
	}

	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Keys','keys') RETURNING id`)
	vendor := func(provider string) int64 {
		return f.scanID("insert vendor "+provider,
			`INSERT INTO ai_vendors (tenant_id, provider) VALUES ($1,$2) RETURNING id`, tenant, provider)
	}
	conn := func(vendorID int64) int64 {
		return f.scanID("insert connection",
			`INSERT INTO ai_connections (vendor_id, name, base_url) VALUES ($1,'Main','') RETURNING id`, vendorID)
	}
	token := func(vendorID, connID int64, name, secret string, chat bool) int64 {
		return f.scanID("insert token "+name,
			`INSERT INTO ai_vendor_tokens (vendor_id, connection_id, name, api_key_encrypted, key_last4, use_for_chat, created_at)
			 VALUES ($1,$2,$3,$4,'1234',$5, now() - make_interval(secs => length($3))) RETURNING id`,
			vendorID, connID, name, secret, chat)
	}

	// Claude: two keys, the newer one chosen for chat.
	claude := vendor("claude")
	cc := conn(claude)
	token(claude, cc, "Old", "enc-old", false)
	token(claude, cc, "Chat", "enc-chat", true)
	// OpenAI: nothing chosen, so the oldest is the chat key.
	openai := vendor("openai")
	oc := conn(openai)
	token(openai, oc, "First key", "enc-first", false)
	token(openai, oc, "Newer", "enc-newer", false)
	// DeepL has no assistant.
	deepl := vendor("deepl")
	token(deepl, conn(deepl), "DeepL", "enc-deepl", false)

	if err := goose.UpTo(sqldb, dir, verAIKeyPurpose); err != nil {
		t.Fatalf("up to key purpose: %v", err)
	}
	f.count(5, `SELECT count(*) FROM ai_vendor_tokens WHERE purpose = 'engine'`)
	f.count(2, `SELECT count(*) FROM ai_vendor_tokens WHERE purpose = 'assistant'`)
	f.count(1, `SELECT count(*) FROM ai_vendor_tokens WHERE purpose = 'assistant' AND vendor_id = $1 AND name = 'Chat'
		AND api_key_encrypted = 'enc-chat' AND connection_id = $2 AND key_last4 = '1234'`, claude, cc)
	f.count(1, `SELECT count(*) FROM ai_vendor_tokens WHERE purpose = 'assistant' AND vendor_id = $1 AND api_key_encrypted = 'enc-first'`, openai)
	f.count(0, `SELECT count(*) FROM ai_vendor_tokens WHERE purpose = 'assistant' AND vendor_id = $1`, deepl)
	// Kept for the old pods of a rolling deploy, which still read it.
	f.count(1, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'ai_vendor_tokens' AND column_name = 'use_for_chat'`)
	// A new assistant key of its own on Claude, named like an engine key
	// there: Down keeps it under another name.
	f.exec("insert assistant key", `INSERT INTO ai_vendor_tokens (vendor_id, connection_id, name, api_key_encrypted, purpose)
		VALUES ($1,$2,'Old','enc-assistant-only','assistant')`, claude, cc)

	if err := goose.DownTo(sqldb, dir, verBeforeAIKeyPurpose); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(1, `SELECT count(*) FROM ai_vendor_tokens WHERE vendor_id = $1 AND use_for_chat AND api_key_encrypted = 'enc-chat'`, claude)
	f.count(1, `SELECT count(*) FROM ai_vendor_tokens WHERE vendor_id = $1 AND name = 'Old (assistant)' AND api_key_encrypted = 'enc-assistant-only'`, claude)
	f.count(1, `SELECT count(*) FROM ai_vendor_tokens WHERE vendor_id = $1 AND name = 'Old' AND api_key_encrypted = 'enc-old'`, claude)
	f.count(3, `SELECT count(*) FROM ai_vendor_tokens WHERE vendor_id = $1`, claude)
	f.count(1, `SELECT count(*) FROM ai_vendor_tokens WHERE vendor_id = $1 AND use_for_chat AND api_key_encrypted = 'enc-first'`, openai)
	f.count(2, `SELECT count(*) FROM ai_vendor_tokens WHERE vendor_id = $1`, openai)
}
