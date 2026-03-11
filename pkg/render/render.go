package render

import "io"

type Template interface {
ExecuteTemplate(wr io.Writer, name string, data any) error
}
