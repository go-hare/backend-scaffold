package item

type CreateRequest struct {
	Name string `json:"name"`
}

type UpdateRequest struct {
	ID   string `path:"id" json:"-"`
	Name string `json:"name"`
}

type GetRequest struct {
	ID string `path:"id" json:"-"`
}

type DeleteRequest struct {
	ID string `path:"id" json:"-"`
}
