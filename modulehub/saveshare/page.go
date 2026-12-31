package saveshare

type GameFacet struct {
	Title string `json:"title"`
	Count int    `json:"count"`
}
type Page struct {
	Items    []Item               `json:"items"`
	Total    int                  `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"pageSize"`
	Games    map[string]GameFacet `json:"games"`
	Regions  []string             `json:"regions"`
	Versions []string             `json:"versions"`
}
