#!/bin/sh
# genproto 全量再生成：schema 差分变更后跑这个。
# 用法: sh genproto/regen.sh（仓库根执行）
set -e
cd "$(dirname "$0")/.."
go build -o .tmp/protogen ./cmd/protogen
for p in 763 764 765 766 767 768 769 770 771 772 773 774; do
  .tmp/protogen -in "data/protos/$p.json" -out "genproto/p$p" -pkg "p$p" -state play
done
echo "全版本再生成完成"
