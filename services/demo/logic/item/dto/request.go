package dto

type CreateRequest struct {
	Name string
}

type GetRequest struct {
	ID string
}

type UpdateRequest struct {
	ID   string
	Name string
}

type DeleteRequest struct {
	ID string
}
