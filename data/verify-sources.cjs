// node data/verify-sources.cjs <minecraft-data 仓库> <分版本报告目录> <差异来源目录>
// 差异来源目录按协议号存放锁定提交中的原始 protocol.json，例如 4.json、776.json。
const { createHash } = require('node:crypto')
const fs = require('node:fs')
const path = require('node:path')
const { protocols } = require('./sources.json')
const names = require('./packet-names-26.json')
const [pc, reports, extra] = process.argv.slice(2)
const used = new Set()
function read(file, hash) {
  const src = fs.readFileSync(file, 'utf8').replace(/\r\n/g, '\n')
  if (createHash('sha256').update(src).digest('hex') !== hash) throw new Error('摘要不符 ' + file)
  return JSON.parse(src)
}
for (const [protocol, spec] of Object.entries(protocols)) {
  const source = spec.source === 'pc' ? path.join(pc, spec.path)
    : path.join(extra, (protocol === '779' ? '778' : protocol) + '.json')
  read(source, spec.upstreamSHA256 || spec.sha256)
  const schema = read(path.join(__dirname, 'protos', protocol + '.json'), spec.sha256)
  if (!spec.packetsSHA256) continue
  const official = read(path.join(reports, spec.gameVersion, 'generated/reports/packets.json'), spec.packetsSHA256)
  let count = 0
  for (const [state, dirs] of Object.entries(official)) {
    for (const [direction, entries] of Object.entries(dirs)) {
      const target = schema[state === 'handshake' ? 'handshaking' : state][direction === 'clientbound' ? 'toClient' : 'toServer']
      const mappings = target.types.packet[1][0].type[1].mappings
      const ids = new Map(Object.entries(mappings).map(([k, v]) => [Number(k), v]))
      // 旧式 0xfe 探服在现代握手状态机之前被识别，不是现代注册表中的包。
      if (state === 'handshake' && ids.get(254) === 'legacy_server_list_ping') ids.delete(254)
      for (const [key, entry] of Object.entries(entries)) {
        const name = key.slice('minecraft:'.length)
        const full = [state, direction, name].join('/')
        const expected = names[full] || name
        if (names[full]) used.add(full)
        if (ids.get(entry.protocol_id) !== expected) throw new Error(protocol + ' ' + full + ' #' + entry.protocol_id + ' 不匹配')
        ids.delete(entry.protocol_id)
        count++
      }
      if (ids.size) throw new Error(protocol + ' ' + state + '/' + direction + ' 存在未核对的包')
    }
  }
  console.log(protocol, count)
}
for (const key of Object.keys(names)) if (!used.has(key)) throw new Error('未使用的包名映射 ' + key)
