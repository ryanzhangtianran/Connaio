package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

var ErrClosing = errors.New("内核正在退出")

// BeginSession holds a process-scoped lease, not a PID flag. The OS releases
// it on a crash. Never unlink the file while another instance may be waiting.
func (c *Core) BeginSession(ctx context.Context) error {
	c.life.Lock()
	defer c.life.Unlock()
	if c.closing.Load() {
		return ErrClosing
	}
	if c.session != nil {
		return nil
	}
	f, err := os.OpenFile(filepath.Join(c.Dir, "core.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for {
		ok, err := tryLock(f)
		if err != nil {
			f.Close()
			return err
		}
		if ok {
			c.session = f
			return nil
		}
		select {
		case <-ctx.Done():
			f.Close()
			return fmt.Errorf("等待上一实例释放内核：%w", ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Shutdown is terminal, unlike Stop (also used for a manual restart). The
// daemon's idle config must be the last write, even if a reconnect was queued.
func (c *Core) Shutdown(idle []byte) error {
	if c.closing.Swap(true) {
		return nil
	}
	c.life.Lock()
	defer c.life.Unlock()
	if c.session != nil {
		defer c.session.Close()
	}
	c.stopChild()
	if !c.Daemon() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := c.reload(ctx, idle); err != nil {
		return fmt.Errorf("恢复空闲配置：%w", err)
	}
	var cfg struct {
		Port   int  `json:"port"`
		Socks  int  `json:"socks-port"`
		Mixed  *int `json:"mixed-port"`
		Redir  int  `json:"redir-port"`
		TProxy int  `json:"tproxy-port"`
		Tun    struct {
			Enable bool `json:"enable"`
		} `json:"tun"`
	}
	if err := c.Do(ctx, http.MethodGet, "/configs", nil, &cfg); err != nil {
		return fmt.Errorf("检查空闲配置：%w", err)
	}
	if cfg.Mixed == nil || *cfg.Mixed != 0 || cfg.Port != 0 || cfg.Socks != 0 || cfg.Redir != 0 || cfg.TProxy != 0 || cfg.Tun.Enable {
		return errors.New("内核未释放代理端口或 TUN")
	}
	return nil
}
