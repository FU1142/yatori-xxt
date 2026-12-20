package xxt

import (
	"context"
	"errors"
	"strings"

	xxtapi "github.com/yatori-dev/yatori-xxt/internal/xxtcore/api"
)

type Client struct {
	accountID string
	provider  Acquirer
}

type Invalidator interface {
	Invalidate(string)
}

func NewClient(provider Acquirer, accountID string) *Client {
	return &Client{provider: provider, accountID: strings.TrimSpace(accountID)}
}

func (client *Client) AccountID() string {
	if client == nil {
		return ""
	}
	return client.accountID
}

func (client *Client) Acquire(ctx context.Context) (*xxtapi.Session, error) {
	if client == nil || client.provider == nil {
		return nil, errors.New("学习通账号 Client 未配置")
	}
	if client.accountID == "" {
		return nil, errors.New("学习通账号 Client 缺少账号 ID")
	}
	if ctx == nil {
		return nil, errors.New("学习通账号 Client 需要 Context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	session, err := client.provider.Acquire(ctx, client.accountID)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, errors.New("学习通账号 Provider 返回空会话")
	}
	return session.Clone(), nil
}

func (client *Client) WorkerSession(ctx context.Context) (*xxtapi.Session, error) {
	return client.Acquire(ctx)
}

func (client *Client) Refresh(ctx context.Context) (*xxtapi.Session, error) {
	if client == nil || client.provider == nil || client.accountID == "" {
		return nil, errors.New("学习通账号 Client 未完整配置")
	}
	if ctx == nil {
		return nil, errors.New("学习通账号 Client 需要 Context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	invalidator, ok := client.provider.(Invalidator)
	if !ok {
		return nil, errors.New("学习通账号 Provider 不支持会话刷新")
	}
	invalidator.Invalidate(client.accountID)
	return client.Acquire(ctx)
}
