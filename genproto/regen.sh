#!/bin/sh
# genproto 全量再生成：schema 差分变更后跑这个。
# 用法: sh genproto/regen.sh（仓库根执行）
set -e
cd "$(dirname "$0")/.."
# 每轮独立构建，不在仓库内复用旧二进制。仅清理本轮生成的工具，保留目标源码。
scratch=$(mktemp -d "${TMPDIR:-/tmp}/mcproto-gen.XXXXXXXX")
trap 'rm -f -- "$scratch/protogen" "$scratch/protogen.exe" && rmdir -- "$scratch"' EXIT
trap 'exit 1' HUP INT TERM
go build -o "$scratch/protogen" ./cmd/protogen
for p in 763 764 765 766 767 768 769 770 771 772 773 774; do
  "$scratch/protogen" -in "data/protos/$p.json" -out "genproto/p$p" -pkg "p$p" -state play
done
echo "全版本再生成完成"
