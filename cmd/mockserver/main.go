// mockserver 压测与验证用假服务器命令行入口。
package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/wcpe/mcproto/testkit"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:26600", "监听地址")
	noise := flag.Int("noise", 0, "每连接每秒噪声包数")
	forge := flag.Bool("forge", false, "模拟 FML3 握手并验证客户端应答")
	report := flag.Int("report", 10, "统计输出间隔秒")
	flag.Parse()

	srv := &testkit.MockServer{
		Addr:        *addr,
		NoisePerSec: *noise,
		Forge:       *forge,
	}
	if err := srv.Listen(); err != nil {
		fmt.Fprintln(os.Stderr, "监听失败:", err)
		os.Exit(1)
	}
	fmt.Println("mock server on", *addr, "forge:", *forge)

	go func() {
		for range time.Tick(time.Duration(*report) * time.Second) {
			pass, fail := srv.ForgeStats()
			fmt.Printf("连接 %d forge验证 pass=%d fail=%d\n", srv.Connections(), pass, fail)
		}
	}()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	srv.Close()
}
