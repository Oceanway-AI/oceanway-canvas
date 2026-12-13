package repository

import (
	"errors"
	"yingce/backend/internal/model"
)

var ErrSuiteMainCanvasProtected = errors.New("项目主画布不能通过独立画布删除入口移除")

func (r *Repository) SuiteBoundCanvasIDs(user string) ([]string, error) {
	var ids []string
	err := r.db.Model(&model.CanvasProject{}).Where("user_id = ? AND project_id <> ''", user).Pluck("id", &ids).Error
	return ids, err
}

// A retained Agent conversation must still authorize each project canvas that
// contributed context, even after its active canvas changes.
func (r *Repository) SuiteAgentCanvasIDs(user, kind, id string) ([]string, error) {
	identity := "COALESCE(NULLIF(e.conversation_id, ''), e.id)"
	q := r.db.Table("cloud_agent_executions e").Select("DISTINCT b.id").Joins("JOIN canvas_projects b ON b.id = e.canvas_id AND b.user_id = e.user_id AND b.project_id <> ''").Where("e.user_id = ?", user)
	switch kind {
	case "conversation":
		q = q.Where(identity+" = ?", id)
	case "run":
		q = q.Where(identity+" IN (SELECT COALESCE(NULLIF(conversation_id, ''), id) FROM cloud_agent_executions WHERE user_id = ? AND id = ?)", user, id)
	case "canvas":
		q = q.Where(identity+" IN (SELECT COALESCE(NULLIF(conversation_id, ''), id) FROM cloud_agent_executions WHERE user_id = ? AND canvas_id = ?)", user, id)
	default:
		return nil, errors.New("invalid agent scope")
	}
	var ids []string
	err := q.Pluck("b.id", &ids).Error
	return ids, err
}
