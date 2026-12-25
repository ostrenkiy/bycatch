package core

import (
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Every failure an operation reports is one of these four classes, plus the hints that
// say what to do next. Hints go most useful first; where a guard refused something, the
// step that respects the guard comes before the flag that overrides it, and two
// alternatives are two hints.

func usage(format string, args ...any) *api.Error {
	return api.Errorf(api.CodeUsage, format, args...)
}

func notFound(format string, args ...any) *api.Error {
	return api.Errorf(api.CodeNotFound, format, args...)
}

func conflict(format string, args ...any) *api.Error {
	return api.Errorf(api.CodeConflict, format, args...)
}

func refused(format string, args ...any) *api.Error {
	return api.Errorf(api.CodeRefused, format, args...)
}

// cmd renders a command line for a hint. The product name lives in internal/brand only.
func cmd(args ...string) string { return brand.Cmd(args...) }

// someText stands for text the caller has to write, in a suggested command.
const someText = `"..."`

// someTask stands for a task id the caller has to fill in, as the help writes it. An
// example id would be the id of a real task in any backlog that has got that far, and
// the command, run as written, would act on it.
const someTask = "T"

func ref(id int64) string  { return api.TaskID(id) }
func qref(id int64) string { return api.QuestionID(id) }
func lref(id int64) string { return api.LessonID(id) }

func noSuchTask(id int64) *api.Error {
	return notFound("%s does not exist", ref(id)).
		Hint("%s lists the tasks that can be worked on", cmd("ready")).
		Hint("%s lists the newest tasks in any state", cmd("query", `"SELECT ref, state, title FROM tasks ORDER BY id DESC LIMIT 20"`))
}

func noSuchQuestion(id int64) *api.Error {
	return notFound("%s does not exist", qref(id)).
		Hint("%s lists the questions that are open", cmd("query", `"SELECT ref, text FROM open_questions"`))
}

func noSuchLesson(id int64) *api.Error {
	return notFound("%s does not exist", lref(id)).
		Hint("%s lists the lessons", cmd("query", `"SELECT ref, kind, body FROM lessons"`))
}
