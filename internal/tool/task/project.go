package task

// ProjectForTask returns the explicitly recorded project for a task. Missing
// tasks and tasks without a project have no project; no path is inferred.
func (s *Service) ProjectForTask(id string) string {
	if s == nil || s.tasks == nil {
		return ""
	}
	task, err := s.tasks.Get(id)
	if err != nil {
		return ""
	}
	return task.Project
}
