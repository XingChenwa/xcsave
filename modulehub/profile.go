package modulehub

type ProfileBadge struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Color string `json:"color"`
}

type CommunityProfile struct {
	Badges    []ProfileBadge `json:"badges,omitempty"`
	Avatar    string         `json:"avatar,omitempty"`
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Bio       string         `json:"bio"`
	Accent    string         `json:"accent"`
	Followers int            `json:"followers"`
	Following int            `json:"following"`
	Followed  bool           `json:"followed"`
	Self      bool           `json:"self"`
	Verified  bool           `json:"verified"`
	Shares    int            `json:"shares"`
}

type ModuleRating struct {
	Average float64 `json:"average"`
	Count   int     `json:"count"`
}

type ModuleReview struct {
	ID             string           `json:"id"`
	ModuleID       string           `json:"moduleId"`
	Author         CommunityProfile `json:"author"`
	Rating         int              `json:"rating"`
	Body           string           `json:"body"`
	Version        string           `json:"version"`
	CreatedAt      int64            `json:"createdAt"`
	UpdatedAt      int64            `json:"updatedAt"`
	Self           bool             `json:"self"`
	Hidden         bool             `json:"hidden,omitempty"`
	Deleted        bool             `json:"deleted,omitempty"`
	ModerationNote string           `json:"moderationNote,omitempty"`
}

type ModuleWork struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version"`
	Platforms   []string `json:"platforms"`
}

type ModuleCommunity struct {
	Publisher  *CommunityProfile `json:"publisher,omitempty"`
	Rating     ModuleRating      `json:"rating"`
	Reviews    []ModuleReview    `json:"reviews"`
	MyReview   *ModuleReview     `json:"myReview,omitempty"`
	Works      []ModuleWork      `json:"works"`
	CanReview  bool              `json:"canReview"`
	SignedIn   bool              `json:"signedIn"`
	NextCursor string            `json:"nextCursor,omitempty"`
}
