// Package model mirrors the shared data types in src/types.ts. Field order and
// JSON tags match the TypeScript shapes so .weave-data/db.json stays
// interchangeable with the frontend.
package model

type Workspace struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	OwnerID    string `json:"ownerId"`
	OwnerName  string `json:"ownerName"`
	OwnerEmail string `json:"ownerEmail"`
	CreatedAt  string `json:"createdAt"`
}

type Project struct {
	ID          string   `json:"id"`
	WorkspaceID string   `json:"workspaceId"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Summary     string   `json:"summary"`
	Icon        string   `json:"icon"`
	Tags        []string `json:"tags"`
	Status      string   `json:"status"` // active | archived
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

type Source struct {
	ID                 string  `json:"id"`
	ProjectID          string  `json:"projectId"`
	Title              string  `json:"title"`
	SourceType         string  `json:"sourceType"`
	OriginalContent    string  `json:"originalContent"`
	OriginalContentRef string  `json:"originalContentRef"`
	FileSizeBytes      int     `json:"fileSizeBytes"`
	ProcessingStatus   string  `json:"processingStatus"` // pending | processing | processed | failed
	ExtractedCount     int     `json:"extractedCount"`
	ImportedAt         string  `json:"importedAt"`
	LastProcessedAt    *string `json:"lastProcessedAt"`
	ErrorMessage       string  `json:"errorMessage,omitempty"`
}

type SourceReference struct {
	SourceID    string `json:"sourceId"`
	SourceTitle string `json:"sourceTitle"`
	SourceType  string `json:"sourceType"`
	Excerpt     string `json:"excerpt"`
	Timestamp   string `json:"timestamp,omitempty"`
}

type KnowledgeItem struct {
	ID                 string            `json:"id"`
	ProjectID          string            `json:"projectId"`
	Title              string            `json:"title"`
	Content            string            `json:"content"`
	KnowledgeType      string            `json:"knowledgeType"`
	Status             string            `json:"status"` // active | archived
	VerificationStatus string            `json:"verificationStatus"`
	SourceReferences   []SourceReference `json:"sourceReferences"`
	Tags               []string          `json:"tags"`
	Version            int               `json:"version"`
	CreatedAt          string            `json:"createdAt"`
	UpdatedAt          string            `json:"updatedAt"`
	CreatedBy          string            `json:"createdBy"`
}

// RelatedItem is used for both potential duplicates and potential contradictions.
type RelatedItem struct {
	ItemID string `json:"itemId"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

type KnowledgeProposal struct {
	ID                       string        `json:"id"`
	ProjectID                string        `json:"projectId"`
	SourceID                 *string       `json:"sourceId"`
	SourceTitle              string        `json:"sourceTitle"`
	SourceType               string        `json:"sourceType"` // a SourceType or "mcp_client"
	ProposedTitle            string        `json:"proposedTitle"`
	ProposedContent          string        `json:"proposedContent"`
	KnowledgeType            string        `json:"knowledgeType"`
	ProposalType             string        `json:"proposalType"` // new | update | contradiction
	Confidence               float64       `json:"confidence"`
	PotentialDuplicates      []RelatedItem `json:"potentialDuplicates"`
	PotentialContradictions  []RelatedItem `json:"potentialContradictions"`
	Excerpt                  string        `json:"excerpt"`
	ProposedTags             []string      `json:"proposedTags"`
	ProposedBy               string        `json:"proposedBy"`
	ReviewStatus             string        `json:"reviewStatus"` // pending | approved | rejected
	ReviewedAt               *string       `json:"reviewedAt"`
	ReviewedBy               *string       `json:"reviewedBy"`
	CreatedAt                string        `json:"createdAt"`
	ResultingKnowledgeItemID string        `json:"resultingKnowledgeItemId,omitempty"`
}

type KnowledgeVersion struct {
	ID                   string  `json:"id"`
	KnowledgeItemID      string  `json:"knowledgeItemId"`
	ProjectID            string  `json:"projectId"`
	VersionNumber        int     `json:"versionNumber"`
	PreviousTitle        string  `json:"previousTitle"`
	NewTitle             string  `json:"newTitle"`
	PreviousContent      string  `json:"previousContent"`
	NewContent           string  `json:"newContent"`
	PreviousVerification *string `json:"previousVerification"`
	NewVerification      string  `json:"newVerification"`
	ChangeDescription    string  `json:"changeDescription"`
	Actor                string  `json:"actor"`
	Timestamp            string  `json:"timestamp"`
}

type ProjectPermissionScope struct {
	ProjectID string `json:"projectId"`
	Access    string `json:"access"` // read | read_propose
}

type Integration struct {
	ID                 string                   `json:"id"`
	WorkspaceID        string                   `json:"workspaceId"`
	Name               string                   `json:"name"`
	ClientLabel        string                   `json:"clientLabel"`
	IntegrationType    string                   `json:"integrationType"`
	ConnectionStatus   string                   `json:"connectionStatus"` // disconnected | connected | revoked
	ProjectPermissions []ProjectPermissionScope `json:"projectPermissions"`
	Permissions        []string                 `json:"permissions"`
	TokenPrefix        string                   `json:"tokenPrefix"`
	TokenValue         string                   `json:"tokenValue"`
	LastActivityAt     *string                  `json:"lastActivityAt"`
	RequestCount       int                      `json:"requestCount"`
	CreatedAt          string                   `json:"createdAt"`
}

type ActivityLog struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspaceId"`
	ProjectID   *string `json:"projectId"`
	ProjectName string  `json:"projectName,omitempty"`
	Type        string  `json:"type"`
	Actor       string  `json:"actor"`
	Description string  `json:"description"`
	Timestamp   string  `json:"timestamp"`
}

type Database struct {
	Workspaces     []Workspace         `json:"workspaces"`
	Projects       []Project           `json:"projects"`
	Sources        []Source            `json:"sources"`
	KnowledgeItems []KnowledgeItem     `json:"knowledgeItems"`
	Proposals      []KnowledgeProposal `json:"proposals"`
	Versions       []KnowledgeVersion  `json:"versions"`
	Integrations   []Integration       `json:"integrations"`
	Activities     []ActivityLog       `json:"activities"`
	// OAuthClients are AI clients (such as ChatGPT) that registered
	// themselves for the MCP OAuth sign-in. Omitted while there are none, so
	// databases without OAuth keep their original shape.
	OAuthClients []OAuthClient `json:"oauthClients,omitempty"`
}

// OAuthClient is a client registered through OAuth dynamic client
// registration (RFC 7591). Clients are public: they hold no secret and prove
// themselves with PKCE instead.
type OAuthClient struct {
	ClientID     string   `json:"clientId"`
	ClientName   string   `json:"clientName"`
	RedirectURIs []string `json:"redirectUris"`
	CreatedAt    string   `json:"createdAt"`
}

// Normalize replaces nil slices with empty ones so they encode as [] (never
// null), matching what the TypeScript server always produced.
func (db *Database) Normalize() {
	db.Workspaces = nonNil(db.Workspaces)
	db.Projects = nonNil(db.Projects)
	db.Sources = nonNil(db.Sources)
	db.KnowledgeItems = nonNil(db.KnowledgeItems)
	db.Proposals = nonNil(db.Proposals)
	db.Versions = nonNil(db.Versions)
	db.Integrations = nonNil(db.Integrations)
	db.Activities = nonNil(db.Activities)
	for i := range db.Projects {
		db.Projects[i].Tags = nonNil(db.Projects[i].Tags)
	}
	for i := range db.KnowledgeItems {
		k := &db.KnowledgeItems[i]
		k.Tags = nonNil(k.Tags)
		k.SourceReferences = nonNil(k.SourceReferences)
	}
	for i := range db.Proposals {
		p := &db.Proposals[i]
		p.PotentialDuplicates = nonNil(p.PotentialDuplicates)
		p.PotentialContradictions = nonNil(p.PotentialContradictions)
		p.ProposedTags = nonNil(p.ProposedTags)
	}
	for i := range db.Integrations {
		in := &db.Integrations[i]
		in.ProjectPermissions = nonNil(in.ProjectPermissions)
		in.Permissions = nonNil(in.Permissions)
	}
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// Ptr returns a pointer to v; handy for nullable string fields.
func Ptr[T any](v T) *T { return &v }

// Prepend inserts v at the front of s (JavaScript's Array.prototype.unshift).
func Prepend[T any](s []T, v T) []T {
	return append([]T{v}, s...)
}
