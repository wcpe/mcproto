// Package version 协议版本注册表与版本协商。
// 版本清单由 data 包内嵌数据驱动；协商策略：
// 客户端宣告协议号命中支持集则按该版本装载 schema，否则拒绝并给出最近支持版本。
package version

import (
	"fmt"
	"sync"

	"github.com/wcpe/mcproto/data"
	"github.com/wcpe/mcproto/schema"
)

// Registry 版本注册表：协议号 → 装载后的 schema 注册表（懒装载+缓存）。
type Registry struct {
	mu      sync.RWMutex
	schemas map[int32]*schema.Registry
}

func NewRegistry() *Registry {
	return &Registry{schemas: map[int32]*schema.Registry{}}
}

// 保持准入集合私有。历史 API 中导出的切片和映射可被消费者修改，不能用于授权加载。
var stableProtocols = func() map[int32]string {
	out := make(map[int32]string, len(data.Versions))
	for _, spec := range data.VersionManifest() {
		if spec.Status == data.VersionStable {
			out[spec.Protocol] = spec.GameVersion
		}
	}
	return out
}()

// Supported 协议号是否受支持。
func Supported(protocol int32) bool {
	_, ok := stableProtocols[protocol]
	return ok
}

var supportedIDs = append([]int32(nil), data.Versions...)

// Nearest 距目标协议号最近的支持版本（版本伪装/提示用）。
func Nearest(protocol int32) int32 {
	best := supportedIDs[0]
	bestDist := abs64(int64(protocol) - int64(best))
	for _, v := range supportedIDs[1:] {
		if d := abs64(int64(protocol) - int64(v)); d < bestDist {
			best, bestDist = v, d
		}
	}
	return best
}

// Load 装载指定协议号 schema（并发安全懒缓存——多 bot 共享同一 Registry 是正路）。
func (r *Registry) Load(protocol int32) (*schema.Registry, error) {
	return r.load(protocol, false)
}

// LoadImported 装载 manifest 中已有的 schema，包括 pending 版本。
// 该方法只供兼容性 harness 使用，不能用于把 pending 版本宣称为稳定支持。
func (r *Registry) LoadImported(protocol int32) (*schema.Registry, error) {
	return r.load(protocol, true)
}

func (r *Registry) load(protocol int32, imported bool) (*schema.Registry, error) {
	// 验收和普通连接可以共用注册表。先判断准入，再复用已装载的数据。
	if !Supported(protocol) && (!imported || !data.IsImported(protocol)) {
		return nil, fmt.Errorf("协议号 %d 不受支持（最近支持版本 %d = %s）", protocol, Nearest(protocol), stableProtocols[Nearest(protocol)])
	}
	r.mu.RLock()
	if reg, ok := r.schemas[protocol]; ok {
		r.mu.RUnlock()
		return reg, nil
	}
	r.mu.RUnlock()
	raw, err := data.Protos.ReadFile(fmt.Sprintf("protos/%d.json", protocol))
	if err != nil {
		return nil, fmt.Errorf("协议号 %d 数据缺失: %w", protocol, err)
	}
	reg, err := schema.LoadProtocol(protocol, raw)
	if err != nil {
		return nil, fmt.Errorf("协议号 %d schema 装载失败: %w", protocol, err)
	}
	// 双检：并发装载同版本时后者覆盖前者（同值无危害）
	r.mu.Lock()
	if existing, ok := r.schemas[protocol]; ok {
		r.mu.Unlock()
		return existing, nil
	}
	r.schemas[protocol] = reg
	r.mu.Unlock()
	return reg, nil
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
