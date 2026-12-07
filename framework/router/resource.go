package router

import "strings"

// ResourceController defines the standard CRUD interface for RESTful resource routing.
type ResourceController[H any] interface {
	Index() H
	Show() H
	Create() H
	Update() H
	Delete() H
}

// Resource binds RESTful resource endpoints to the controller actions.
func Resource[H any](r Router[H], path string, ctrl ResourceController[H]) {
	basePath := "/" + strings.Trim(path, "/")
	itemPath := basePath + "/{id}"

	r.Get(basePath, ctrl.Index())
	r.Post(basePath, ctrl.Create())
	r.Get(itemPath, ctrl.Show())
	r.Put(itemPath, ctrl.Update())
	r.Delete(itemPath, ctrl.Delete())
}
