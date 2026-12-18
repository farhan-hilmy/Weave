package store

import (
	"time"

	"weave/internal/model"
)

func hoursAgo(h float64) string {
	return FormatTime(time.Now().Add(-time.Duration(h * float64(time.Hour))))
}

func daysAgo(d float64) string {
	return FormatTime(time.Now().Add(-time.Duration(d * 24 * float64(time.Hour))))
}

func newToken() (value, prefix string) { return GenerateAPIToken() }

// Seed builds the demo workspace used on first start and by /api/demo/reset.
func Seed() *model.Database {
	const (
		wsID       = "ws_northstar"
		projAtlas  = "proj_atlas_auth"
		projLoom   = "proj_loom_billing"
		projBeacon = "proj_beacon_sync"
		owner      = "Farhan Hilmy"
		extractor  = "Weave Extractor"
	)

	tokClaude, tokClaudePrefix := newToken()
	tokCursor, tokCursorPrefix := newToken()
	tokRest, tokRestPrefix := newToken()
	tokMcp, tokMcpPrefix := newToken()

	ref := func(sourceID, title, sourceType, excerpt, ts string) []model.SourceReference {
		return []model.SourceReference{{
			SourceID: sourceID, SourceTitle: title, SourceType: sourceType,
			Excerpt: excerpt, Timestamp: ts,
		}}
	}

	const (
		atlasClaudeTitle = "Claude Thread: Refresh Token Reuse & Cookie Strategy"
		atlasRFCTitle    = "RFC-014: Dual-Validation Rollout & PKCE Spec"
		loomTitle        = "ChatGPT Architecture Review: Stripe Idempotency & Rollups"
		beaconTitle      = "Gemini Notes: Field Inspection Conflict Resolution"
	)

	db := &model.Database{
		Workspaces: []model.Workspace{
			{
				ID: wsID, Name: "Northstar Engineering", Slug: "northstar-engineering",
				OwnerID: "usr_owner_1", OwnerName: owner, OwnerEmail: "farhanmuftihilmy@gmail.com",
				CreatedAt: daysAgo(42),
			},
			{
				ID: "ws_sandbox", Name: "Personal Sandbox", Slug: "personal-sandbox",
				OwnerID: "usr_owner_1", OwnerName: owner, OwnerEmail: "farhanmuftihilmy@gmail.com",
				CreatedAt: daysAgo(12),
			},
		},
		Projects: []model.Project{
			{
				ID: projAtlas, WorkspaceID: wsID, Name: "Atlas Auth Migration",
				Description: "Migrating legacy session cookies to short-lived JWT access tokens, rotating refresh tokens, and OAuth2 PKCE across web and mobile clients.",
				Summary:     "Core identity migration for 180k active accounts. Standardized on RS256 15-minute access tokens, HTTP-only refresh rotation with reuse detection, and zero-downtime dual-verification during the 30-day rollout window.",
				Icon:        "shield", Tags: []string{"security", "identity", "oauth2", "q4-roadmap"},
				Status: "active", CreatedAt: daysAgo(24), UpdatedAt: hoursAgo(2),
			},
			{
				ID: projLoom, WorkspaceID: wsID, Name: "Loom Billing Engine",
				Description: "Usage-based metering pipeline, idempotent Stripe webhook ingestion, and immutable invoice ledger for enterprise seat + compute billing.",
				Summary:     "Event-sourced usage aggregator backed by idempotency keys and a double-entry ledger. Enforces hourly rollup thresholds before Stripe invoice finalization.",
				Icon:        "database", Tags: []string{"billing", "stripe", "ledger"},
				Status: "active", CreatedAt: daysAgo(18), UpdatedAt: hoursAgo(9),
			},
			{
				ID: projBeacon, WorkspaceID: wsID, Name: "Beacon Mobile Sync",
				Description: "Offline-first delta sync protocol and conflict resolution strategy for field inspection clients on iOS and Android.",
				Summary:     "Uses hybrid logical clocks (HLC) with field-level last-writer-wins for notes and explicit conflict queues for inspection sign-offs.",
				Icon:        "compass", Tags: []string{"mobile", "offline-sync", "crdt"},
				Status: "active", CreatedAt: daysAgo(11), UpdatedAt: daysAgo(1),
			},
		},
		Sources: []model.Source{
			{
				ID: "src_atlas_claude_1", ProjectID: projAtlas, Title: atlasClaudeTitle, SourceType: "claude",
				OriginalContentRef: "manual-import/claude-refresh-token-2026-12-08.md",
				FileSizeBytes:      2480, ProcessingStatus: "processed", ExtractedCount: 4,
				ImportedAt: daysAgo(5), LastProcessedAt: model.Ptr(daysAgo(5)),
				OriginalContent: `User: We are migrating Atlas from Redis session cookies to JWTs. Mobile needs bearer tokens, web needs XSS protection. How should we structure refresh tokens?

Claude: For hybrid web + mobile clients, separate the transport while unifying the token rotation model:
1. Keep access tokens short-lived (15 minutes) signed with RS256 so downstream microservices verify signatures offline using JWKS.
2. On Web, deliver the refresh token inside an HttpOnly, Secure, SameSite=Lax cookie scoped strictly to /api/auth/refresh so JavaScript cannot read it.
3. On iOS/Android, store the refresh token in the OS Keychain / Keystore and send it explicitly to /api/auth/refresh.
4. Implement strict refresh token family rotation: every refresh mints a new token and invalidates the previous one. If a previously rotated token is replayed, revoke the entire token family immediately and force re-authentication.

User: Agreed on RS256 and 15-minute expiry. Also remember our enterprise SOC2 requirement: audit logs must retain every token revocation event for at least 365 days, and we cannot break existing v1 mobile clients until March 2027.`,
			},
			{
				ID: "src_atlas_md_2", ProjectID: projAtlas, Title: atlasRFCTitle, SourceType: "markdown",
				OriginalContentRef: "docs/rfcs/rfc-014-pkce-rollout.md",
				FileSizeBytes:      1940, ProcessingStatus: "processed", ExtractedCount: 3,
				ImportedAt: daysAgo(2), LastProcessedAt: model.Ptr(daysAgo(2)),
				OriginalContent: `# RFC-014: Dual-Validation & PKCE Rollout

## Constraints
- Gateway must accept both legacy Redis session cookies and RS256 JWTs during the 30-day migration window.
- Public SPA and mobile OAuth flows must enforce PKCE (S256) with no embedded client secrets.

## Open Decisions & Ideas
- Should we switch JWT signing from RS256 to EdDSA (Ed25519) in phase 2 to reduce token payload size?
- Assumption: Legacy mobile app v3.4 users will auto-upgrade within 60 days of the forced banner.
- Idea: Add a /api/auth/sessions endpoint so users can inspect and revoke active device families in Settings.`,
			},
			{
				ID: "src_loom_chatgpt_1", ProjectID: projLoom, Title: loomTitle, SourceType: "chatgpt",
				OriginalContentRef: "manual-import/chatgpt-loom-billing.txt",
				FileSizeBytes:      1720, ProcessingStatus: "processed", ExtractedCount: 3,
				ImportedAt: daysAgo(6), LastProcessedAt: model.Ptr(daysAgo(6)),
				OriginalContent: `User: Our usage metering workers occasionally deliver duplicate compute events from Kafka. How do we prevent double-charging customers?

ChatGPT: Use a deterministic idempotency key composed of (tenant_id, meter_name, event_uuid) with a unique database constraint on the raw usage ledger. Aggregate metered usage into hourly buckets before syncing invoice line items to Stripe.

User: Good. Also Stripe webhook handlers must verify the Stripe-Signature header with raw request body bytes before JSON parsing, and every ledger adjustment must be append-only (never UPDATE historical rows).`,
			},
			{
				ID: "src_beacon_gemini_1", ProjectID: projBeacon, Title: beaconTitle, SourceType: "gemini",
				OriginalContentRef: "manual-import/gemini-beacon-crdt.md",
				FileSizeBytes:      1460, ProcessingStatus: "processed", ExtractedCount: 2,
				ImportedAt: daysAgo(3), LastProcessedAt: model.Ptr(daysAgo(3)),
				OriginalContent: `Gemini Design Summary:
- Field inspectors often work in underground basements with zero cellular connectivity for 4–6 hours.
- Offline queue must persist up to 500 pending inspection mutations locally in SQLite without blocking UI frames.
- Safety sign-off fields must never silently overwrite via Last-Writer-Wins; conflicting sign-offs must enter a supervisor resolution state.`,
			},
		},
		KnowledgeItems: []model.KnowledgeItem{
			{
				ID: "kn_atlas_1", ProjectID: projAtlas,
				Title:         "Access tokens use RS256 with 15-minute TTL",
				Content:       "All Atlas access tokens are stateless JWTs signed with RS256 and expire after 15 minutes. Downstream services verify signatures locally via the cached JWKS endpoint without synchronous auth database lookups.",
				KnowledgeType: "decision", Status: "active", VerificationStatus: "confirmed",
				SourceReferences: ref("src_atlas_claude_1", atlasClaudeTitle, "claude",
					"Keep access tokens short-lived (15 minutes) signed with RS256 so downstream microservices verify signatures offline using JWKS.", daysAgo(5)),
				Tags: []string{"jwt", "rs256", "tokens"}, Version: 2,
				CreatedAt: daysAgo(5), UpdatedAt: daysAgo(3), CreatedBy: owner,
			},
			{
				ID: "kn_atlas_2", ProjectID: projAtlas,
				Title:         "Web refresh tokens stored in scoped HttpOnly cookies",
				Content:       "Browser clients receive refresh tokens strictly via HttpOnly, Secure, SameSite=Lax cookies scoped to Path=/api/auth/refresh so client-side JavaScript cannot access refresh credentials.",
				KnowledgeType: "decision", Status: "active", VerificationStatus: "confirmed",
				SourceReferences: ref("src_atlas_claude_1", atlasClaudeTitle, "claude",
					"On Web, deliver the refresh token inside an HttpOnly, Secure, SameSite=Lax cookie scoped strictly to /api/auth/refresh.", daysAgo(5)),
				Tags: []string{"cookies", "xss", "web"}, Version: 1,
				CreatedAt: daysAgo(5), UpdatedAt: daysAgo(5), CreatedBy: owner,
			},
			{
				ID: "kn_atlas_3", ProjectID: projAtlas,
				Title:         "Token family revocation on refresh replay",
				Content:       "Each refresh token belongs to a rotation family. Replaying a previously rotated refresh token triggers immediate revocation of the entire token family and forces re-authentication.",
				KnowledgeType: "requirement", Status: "active", VerificationStatus: "confirmed",
				SourceReferences: ref("src_atlas_claude_1", atlasClaudeTitle, "claude",
					"If a previously rotated token is replayed, revoke the entire token family immediately and force re-authentication.", daysAgo(5)),
				Tags: []string{"security", "refresh-rotation"}, Version: 1,
				CreatedAt: daysAgo(5), UpdatedAt: daysAgo(5), CreatedBy: owner,
			},
			{
				ID: "kn_atlas_4", ProjectID: projAtlas,
				Title:         "SOC2 requires 365-day revocation audit retention",
				Content:       "Every token revocation, family invalidation, and failed refresh replay must be written to an immutable audit log retained for at least 365 days.",
				KnowledgeType: "constraint", Status: "active", VerificationStatus: "confirmed",
				SourceReferences: ref("src_atlas_claude_1", atlasClaudeTitle, "claude",
					"Enterprise SOC2 requirement: audit logs must retain every token revocation event for at least 365 days.", daysAgo(5)),
				Tags: []string{"soc2", "compliance", "audit"}, Version: 1,
				CreatedAt: daysAgo(4), UpdatedAt: daysAgo(4), CreatedBy: owner,
			},
			{
				ID: "kn_atlas_5", ProjectID: projAtlas,
				Title:         "Dual-validation gateway support during 30-day rollout",
				Content:       "The API gateway must verify both legacy Redis session cookies and new RS256 JWT bearer tokens concurrently throughout the 30-day migration window without breaking v1 mobile clients.",
				KnowledgeType: "constraint", Status: "active", VerificationStatus: "confirmed",
				SourceReferences: ref("src_atlas_md_2", atlasRFCTitle, "markdown",
					"Gateway must accept both legacy Redis session cookies and RS256 JWTs during the 30-day migration window.", daysAgo(2)),
				Tags: []string{"migration", "gateway"}, Version: 1,
				CreatedAt: daysAgo(2), UpdatedAt: daysAgo(2), CreatedBy: owner,
			},
			{
				ID: "kn_atlas_6", ProjectID: projAtlas,
				Title:         "Legacy mobile v3.4 upgrade timeline",
				Content:       "Assumes at least 95% of legacy mobile app v3.4 users will upgrade within 60 days of showing the in-app update banner.",
				KnowledgeType: "assumption", Status: "active", VerificationStatus: "inferred",
				SourceReferences: ref("src_atlas_md_2", atlasRFCTitle, "markdown",
					"Assumption: Legacy mobile app v3.4 users will auto-upgrade within 60 days of the forced banner.", daysAgo(2)),
				Tags: []string{"mobile", "rollout"}, Version: 1,
				CreatedAt: daysAgo(2), UpdatedAt: daysAgo(2), CreatedBy: owner,
			},
			{
				ID: "kn_loom_1", ProjectID: projLoom,
				Title:         "Deterministic idempotency keys on metered usage events",
				Content:       "All Kafka usage metering events must enforce uniqueness on (tenant_id, meter_name, event_uuid) at the ledger layer to guarantee at-most-once billing.",
				KnowledgeType: "requirement", Status: "active", VerificationStatus: "confirmed",
				SourceReferences: ref("src_loom_chatgpt_1", loomTitle, "chatgpt",
					"Use a deterministic idempotency key composed of (tenant_id, meter_name, event_uuid) with a unique database constraint.", daysAgo(6)),
				Tags: []string{"idempotency", "kafka", "metering"}, Version: 1,
				CreatedAt: daysAgo(6), UpdatedAt: daysAgo(6), CreatedBy: owner,
			},
			{
				ID: "kn_loom_2", ProjectID: projLoom,
				Title:         "Append-only immutable billing ledger",
				Content:       "Historical invoice and credit ledger entries are strictly append-only. Corrections must emit compensating credit/debit entries rather than mutating existing rows.",
				KnowledgeType: "constraint", Status: "active", VerificationStatus: "confirmed",
				SourceReferences: ref("src_loom_chatgpt_1", loomTitle, "chatgpt",
					"Every ledger adjustment must be append-only (never UPDATE historical rows).", daysAgo(6)),
				Tags: []string{"ledger", "accounting"}, Version: 1,
				CreatedAt: daysAgo(6), UpdatedAt: daysAgo(6), CreatedBy: owner,
			},
			{
				ID: "kn_beacon_1", ProjectID: projBeacon,
				Title:         "Local SQLite queue capacity for 500 offline mutations",
				Content:       "Mobile clients must buffer at least 500 pending field inspection mutations in local SQLite storage during extended 4–6 hour offline underground sessions.",
				KnowledgeType: "fact", Status: "active", VerificationStatus: "confirmed",
				SourceReferences: ref("src_beacon_gemini_1", beaconTitle, "gemini",
					"Offline queue must persist up to 500 pending inspection mutations locally in SQLite without blocking UI frames.", daysAgo(3)),
				Tags: []string{"sqlite", "offline"}, Version: 1,
				CreatedAt: daysAgo(3), UpdatedAt: daysAgo(3), CreatedBy: owner,
			},
		},
		Proposals: []model.KnowledgeProposal{
			{
				ID: "prop_atlas_1", ProjectID: projAtlas, SourceID: model.Ptr("src_atlas_md_2"),
				SourceTitle: atlasRFCTitle, SourceType: "markdown",
				ProposedTitle:   "Enforce PKCE (S256) on all public OAuth2 clients",
				ProposedContent: "All public SPA and native mobile OAuth2 authorization code flows must require PKCE with S256 code challenges and prohibit embedded client secrets.",
				KnowledgeType:   "requirement", ProposalType: "new", Confidence: 0.94,
				PotentialDuplicates: []model.RelatedItem{}, PotentialContradictions: []model.RelatedItem{},
				Excerpt:      "Public SPA and mobile OAuth flows must enforce PKCE (S256) with no embedded client secrets.",
				ProposedTags: []string{"oauth2", "pkce", "mobile"}, ProposedBy: extractor,
				ReviewStatus: "pending", CreatedAt: hoursAgo(5),
			},
			{
				ID: "prop_atlas_2", ProjectID: projAtlas, SourceID: model.Ptr("src_atlas_md_2"),
				SourceTitle: atlasRFCTitle, SourceType: "markdown",
				ProposedTitle:   "Switch JWT signing algorithm from RS256 to EdDSA",
				ProposedContent: "Replace RS256 asymmetric JWT signing with EdDSA (Ed25519) in Phase 2 to shrink token headers and accelerate signature verification.",
				KnowledgeType:   "question", ProposalType: "contradiction", Confidence: 0.78,
				PotentialDuplicates: []model.RelatedItem{},
				PotentialContradictions: []model.RelatedItem{{
					ItemID: "kn_atlas_1", Title: "Access tokens use RS256 with 15-minute TTL",
					Reason: "Confirmed decision kn_atlas_1 specifies RS256 signing across downstream JWKS verifiers; adopting EdDSA requires dual-key JWKS rotation.",
				}},
				Excerpt:      "Should we switch JWT signing from RS256 to EdDSA (Ed25519) in phase 2 to reduce token payload size?",
				ProposedTags: []string{"jwt", "cryptography"}, ProposedBy: extractor,
				ReviewStatus: "pending", CreatedAt: hoursAgo(4),
			},
			{
				ID: "prop_atlas_3", ProjectID: projAtlas, SourceID: model.Ptr("src_atlas_md_2"),
				SourceTitle: atlasRFCTitle, SourceType: "markdown",
				ProposedTitle:   "Expose user session management endpoint",
				ProposedContent: "Add GET /api/auth/sessions and DELETE /api/auth/sessions/:familyId so users can view active devices and revoke individual refresh token families.",
				KnowledgeType:   "idea", ProposalType: "new", Confidence: 0.87,
				PotentialDuplicates: []model.RelatedItem{{
					ItemID: "kn_atlas_3", Title: "Token family revocation on refresh replay",
					Reason: "Related to token family management, though user-initiated revocation is a distinct endpoint feature.",
				}},
				PotentialContradictions: []model.RelatedItem{},
				Excerpt:                 "Idea: Add a /api/auth/sessions endpoint so users can inspect and revoke active device families in Settings.",
				ProposedTags:            []string{"api", "sessions"}, ProposedBy: extractor,
				ReviewStatus: "pending", CreatedAt: hoursAgo(3),
			},
			{
				ID: "prop_loom_1", ProjectID: projLoom, SourceID: model.Ptr("src_loom_chatgpt_1"),
				SourceTitle: loomTitle, SourceType: "chatgpt",
				ProposedTitle:   "Verify raw body Stripe-Signature before JSON parsing",
				ProposedContent: "All incoming Stripe webhook endpoints must validate the Stripe-Signature HMAC against raw unparsed request bytes before any JSON middleware runs.",
				KnowledgeType:   "requirement", ProposalType: "new", Confidence: 0.96,
				PotentialDuplicates: []model.RelatedItem{}, PotentialContradictions: []model.RelatedItem{},
				Excerpt:      "Stripe webhook handlers must verify the Stripe-Signature header with raw request body bytes before JSON parsing.",
				ProposedTags: []string{"stripe", "webhooks", "security"}, ProposedBy: extractor,
				ReviewStatus: "pending", CreatedAt: hoursAgo(8),
			},
			{
				ID: "prop_beacon_1", ProjectID: projBeacon, SourceID: model.Ptr("src_beacon_gemini_1"),
				SourceTitle: beaconTitle, SourceType: "gemini",
				ProposedTitle:   "Route safety sign-off conflicts to supervisor queue",
				ProposedContent: "Safety sign-off fields must never resolve via Last-Writer-Wins; concurrent edits must transition the inspection record to a supervisor review state.",
				KnowledgeType:   "constraint", ProposalType: "new", Confidence: 0.92,
				PotentialDuplicates: []model.RelatedItem{}, PotentialContradictions: []model.RelatedItem{},
				Excerpt:      "Safety sign-off fields must never silently overwrite via Last-Writer-Wins; conflicting sign-offs must enter a supervisor resolution state.",
				ProposedTags: []string{"conflict-resolution", "safety"}, ProposedBy: extractor,
				ReviewStatus: "pending", CreatedAt: daysAgo(1),
			},
		},
		Versions: []model.KnowledgeVersion{
			{
				ID: "ver_atlas_1_v1", KnowledgeItemID: "kn_atlas_1", ProjectID: projAtlas, VersionNumber: 1,
				PreviousTitle: "", NewTitle: "Access tokens use RS256 JWTs",
				PreviousContent: "", NewContent: "All Atlas access tokens are stateless JWTs signed with RS256 and expire after 30 minutes.",
				PreviousVerification: nil, NewVerification: "extracted",
				ChangeDescription: "Approved initial extraction from Claude architecture thread",
				Actor:             owner, Timestamp: daysAgo(5),
			},
			{
				ID: "ver_atlas_1_v2", KnowledgeItemID: "kn_atlas_1", ProjectID: projAtlas, VersionNumber: 2,
				PreviousTitle:        "Access tokens use RS256 JWTs",
				NewTitle:             "Access tokens use RS256 with 15-minute TTL",
				PreviousContent:      "All Atlas access tokens are stateless JWTs signed with RS256 and expire after 30 minutes.",
				NewContent:           "All Atlas access tokens are stateless JWTs signed with RS256 and expire after 15 minutes. Downstream services verify signatures locally via the cached JWKS endpoint without synchronous auth database lookups.",
				PreviousVerification: model.Ptr("extracted"), NewVerification: "confirmed",
				ChangeDescription: "Tightened access token TTL from 30m to 15m and confirmed JWKS offline verification",
				Actor:             owner, Timestamp: daysAgo(3),
			},
		},
		Integrations: []model.Integration{
			{
				ID: "int_mcp_primary", WorkspaceID: wsID, Name: "Workspace MCP Server",
				ClientLabel: "Model Context Protocol (JSON-RPC 2.0)", IntegrationType: "mcp",
				ConnectionStatus: "disconnected",
				ProjectPermissions: []model.ProjectPermissionScope{
					{ProjectID: projAtlas, Access: "read_propose"},
					{ProjectID: projLoom, Access: "read_propose"},
					{ProjectID: projBeacon, Access: "read"},
				},
				Permissions: []string{"read_context", "propose_knowledge", "read_sources"},
				TokenPrefix: tokMcpPrefix, TokenValue: tokMcp, CreatedAt: daysAgo(10),
			},
			{
				ID: "int_claude_desktop", WorkspaceID: wsID, Name: "Claude Desktop",
				ClientLabel: "Anthropic Claude via MCP", IntegrationType: "claude",
				ConnectionStatus: "disconnected",
				ProjectPermissions: []model.ProjectPermissionScope{
					{ProjectID: projAtlas, Access: "read_propose"},
					{ProjectID: projLoom, Access: "read"},
				},
				Permissions: []string{"read_context", "propose_knowledge"},
				TokenPrefix: tokClaudePrefix, TokenValue: tokClaude, CreatedAt: daysAgo(8),
			},
			{
				ID: "int_cursor_ide", WorkspaceID: wsID, Name: "Cursor IDE",
				ClientLabel: "Cursor Agent via MCP", IntegrationType: "cursor",
				ConnectionStatus: "disconnected",
				ProjectPermissions: []model.ProjectPermissionScope{
					{ProjectID: projAtlas, Access: "read_propose"},
					{ProjectID: projBeacon, Access: "read_propose"},
				},
				Permissions: []string{"read_context", "propose_knowledge", "read_sources"},
				TokenPrefix: tokCursorPrefix, TokenValue: tokCursor, CreatedAt: daysAgo(6),
			},
			{
				ID: "int_rest_api", WorkspaceID: wsID, Name: "REST Context API",
				ClientLabel: "Direct HTTP / Bearer Token", IntegrationType: "rest_api",
				ConnectionStatus: "disconnected",
				ProjectPermissions: []model.ProjectPermissionScope{
					{ProjectID: projAtlas, Access: "read"},
					{ProjectID: projLoom, Access: "read"},
					{ProjectID: projBeacon, Access: "read"},
				},
				Permissions: []string{"read_context", "read_sources"},
				TokenPrefix: tokRestPrefix, TokenValue: tokRest, CreatedAt: daysAgo(5),
			},
		},
		Activities: []model.ActivityLog{
			{
				ID: "act_1", WorkspaceID: wsID, ProjectID: model.Ptr(projAtlas), ProjectName: "Atlas Auth Migration",
				Type: "source_imported", Actor: owner,
				Description: "Imported RFC-014: Dual-Validation Rollout & PKCE Spec (Markdown)", Timestamp: daysAgo(2),
			},
			{
				ID: "act_2", WorkspaceID: wsID, ProjectID: model.Ptr(projAtlas), ProjectName: "Atlas Auth Migration",
				Type: "source_processed", Actor: extractor,
				Description: "Generated 3 knowledge proposals from RFC-014 (1 potential contradiction flagged)", Timestamp: hoursAgo(5),
			},
			{
				ID: "act_3", WorkspaceID: wsID, ProjectID: model.Ptr(projAtlas), ProjectName: "Atlas Auth Migration",
				Type: "knowledge_updated", Actor: owner,
				Description: `Updated "Access tokens use RS256 with 15-minute TTL" to v2 (Confirmed)`, Timestamp: daysAgo(3),
			},
			{
				ID: "act_4", WorkspaceID: wsID, ProjectID: model.Ptr(projLoom), ProjectName: "Loom Billing Engine",
				Type: "proposal_approved", Actor: owner,
				Description: `Approved "Deterministic idempotency keys on metered usage events"`, Timestamp: daysAgo(6),
			},
			{
				ID: "act_5", WorkspaceID: wsID, ProjectID: model.Ptr(projBeacon), ProjectName: "Beacon Mobile Sync",
				Type: "source_imported", Actor: owner,
				Description: "Imported Gemini Notes: Field Inspection Conflict Resolution", Timestamp: daysAgo(3),
			},
		},
	}
	db.Normalize()
	return db
}
