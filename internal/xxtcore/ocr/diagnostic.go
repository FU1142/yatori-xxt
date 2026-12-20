package ocr

import (
	"fmt"
	"runtime/debug"
)

type DiagnosticError struct {
	Stage   string
	Details string
	Cause   error
	Stack   string
}

func (e *DiagnosticError) Error() string {
	message := fmt.Sprintf("OCR %s失败", e.Stage)
	if e.Details != "" {
		message += ": " + e.Details
	}
	if e.Cause != nil {
		message += ": " + e.Cause.Error()
	}
	if e.Stack != "" {
		message += "\n完整堆栈:\n" + e.Stack
	}
	return message
}

func (e *DiagnosticError) Unwrap() error { return e.Cause }

func diagnostic(stage, details string, cause error) error {
	return &DiagnosticError{Stage: stage, Details: details, Cause: cause}
}

func diagnosticPanic(stage string, recovered any) error {
	return &DiagnosticError{
		Stage: stage,
		Cause: fmt.Errorf("panic: %v", recovered),
		Stack: string(debug.Stack()),
	}
}

func NewPanicError(stage string, recovered any) error {
	return diagnosticPanic(stage, recovered)
}
