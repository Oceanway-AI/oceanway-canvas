package repository

// Native project IDs must not become unscoped canvas tasks when a client omits
// or changes its source marker. Both lookups use the project primary key.
func (r *Repository) IsNativeWorkspaceProject(id string) (bool, error) {
	var exists bool
	err := r.db.Raw(`SELECT EXISTS (SELECT 1 FROM drama_productions WHERE project_id = ?)
		OR EXISTS (SELECT 1 FROM ecommerce_projects WHERE id = ?)`, id, id).Scan(&exists).Error
	return exists, err
}
