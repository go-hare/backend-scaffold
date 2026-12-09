package service

import (
	"example.com/backend-scaffold/kitex_gen/demo"
	"example.com/backend-scaffold/services/demo/logic/item"
)

type Handler struct{ items item.Logic }

func New(items item.Logic) demo.DemoService { return &Handler{items: items} }
