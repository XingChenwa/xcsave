package modulehub

type Conversation struct {
	ID      int64  `json:"id"`
	Body    string `json:"body"`
	Ref     string `json:"ref"`
	Updated int64  `json:"updated"`
	Closed  bool   `json:"closed"`
}

type Reply struct {
	ID      int64  `json:"id"`
	Body    string `json:"body"`
	Staff   bool   `json:"staff"`
	Created int64  `json:"created"`
}
