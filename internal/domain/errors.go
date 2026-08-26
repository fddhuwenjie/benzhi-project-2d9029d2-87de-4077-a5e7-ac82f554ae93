package domain

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound          = errors.New("未找到指定轮次")
	ErrRevisionConflict  = errors.New("轮次已被其他操作更新")
	ErrRequestIDRequired = errors.New("request_id 不能为空")
	ErrInvalidTransition = errors.New("当前状态不允许此操作")
	ErrClosed            = errors.New("轮次已关闭，内容不可修改")
)

type ValidationError struct {
	Fields map[string]string `json:"fields"`
}

func (e *ValidationError) Error() string {
	return "业务字段校验失败"
}

func NewValidationError(field, message string) *ValidationError {
	return &ValidationError{Fields: map[string]string{field: message}}
}

func AddValidation(fields map[string]string, field, message string) {
	if _, exists := fields[field]; !exists {
		fields[field] = message
	}
}

type IdempotencyMismatchError struct {
	RequestID string
}

func (e *IdempotencyMismatchError) Error() string {
	return fmt.Sprintf("request_id %q 已用于不同操作", e.RequestID)
}
