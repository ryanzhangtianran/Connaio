import test from "node:test";
import assert from "node:assert/strict";
import { combineOverrideParts, findOverriddenLines, highlightYaml, parseOutline, toLineRanges } from "../src/yamlHighlight.ts";

const stripTags = (html: string) =>
  html
    .replace(/<[^>]+>/g, "")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&amp;/g, "&");

test("highlightYaml preserves exact text and escapes HTML", () => {
  const src = `port: 7890 # <script>alert(1)</script>\nproxies:\n  - { name: "HK & JP", server: 1.2.3.4, port: 443 }`;
  const html = highlightYaml(src, "");
  assert.ok(!html.includes("<script>"));
  assert.equal(stripTags(html), src + "\n ");
});

test("highlightYaml highlights cross-token queries and marks active match", () => {
  const src = "mixed-port: 7890\nrules:\n  - DOMAIN-SUFFIX,google.com,Proxy";
  const html1 = highlightYaml(src, "port: 7890", src.indexOf("port: 7890"));
  assert.ok(html1.includes('class="hl-match active"'));
  assert.equal(stripTags(html1), src + "\n ");

  const html2 = highlightYaml(src, "DOMAIN-SUFFIX,google");
  assert.ok(html2.includes('class="hl-match"'));
  assert.equal(stripTags(html2), src + "\n ");
});

test("highlightYaml does not treat flow-array URLs or IPv6 as keys", () => {
  const src = "dns:\n  nameserver: [https://doh.pub/dns-query, 2001:db8::1]";
  const html = highlightYaml(src, "");
  assert.ok(html.includes('<span class="hl-str">https://doh.pub/dns-query</span>'));
  assert.ok(html.includes('<span class="hl-num">2001:db8::1</span>'));
  assert.ok(!html.includes('<span class="hl-key">https</span>'));
});

test("highlightYaml resets rules mode after quoted or dotted top-level keys", () => {
  const src = 'rules:\n  - DOMAIN,a.com,DIRECT\n"extra.key":\n  - DOMAIN,b.com,DIRECT';
  const html = highlightYaml(src, "");
  const lines = html.split("\n");
  assert.ok(lines[1].includes('<span class="hl-key">DOMAIN</span>'));
  assert.ok(!lines[3].includes('<span class="hl-key">DOMAIN</span>'));
});

test("parseOutline ignores hyphenated name keys, non-list hyphens, and keeps stable IDs", () => {
  const yaml1 = [
    "mixed-port: 7890",
    "proxies:",
    "  - { interface-name: eth0, name: HK-1, type: ss }",
    "  -not-a-list-item",
    "  - name: JP-1",
    "    type: trojan",
  ].join("\n");
  const toc1 = parseOutline(yaml1);
  const proxies1 = toc1.find((s) => s.label === "proxies")!;
  assert.ok(proxies1);
  assert.equal(proxies1.count, 2);
  assert.deepEqual(proxies1.children.map((c) => c.label), ["HK-1", "JP-1"]);

  // Inserting lines above keeps section ID identical so expanded TOC stays open.
  const toc2 = parseOutline("# comment\n# another\n" + yaml1);
  const proxies2 = toc2.find((s) => s.label === "proxies")!;
  assert.equal(proxies2.id, proxies1.id);
});

test("combineOverrideParts merges shared top-level keys without duplication", () => {
  const clash = "ipv6: false\nprepend-proxies:\n  - name: HK\n    type: ss\n";
  const connaio = "capture:\n  mode: process-tun\nprepend-proxies:\n  - name: Tailscale\n    type: tailscale\n";
  const merged = combineOverrideParts(clash, connaio);
  assert.equal((merged.match(/^prepend-proxies:/gm) ?? []).length, 1);
  assert.ok(merged.indexOf("Tailscale") < merged.indexOf("HK"));
  assert.ok(merged.includes("ipv6: false"));
  assert.ok(merged.includes("capture:"));
  assert.equal(combineOverrideParts("", ""), "");
});

test("findOverriddenLines marks only overridden sections, partial VPN fields, patches, and prepended rules", () => {
  const base = [
    "dns:",
    "  enable: true",
    "  prefer-h3: false",
    "proxies:",
    "  - name: GIA",
    "    type: vless",
    "    udp: true",
    "  - name: Tailscale",
    "    type: tailscale",
    "    accept-routes: true",
    "    ip-version: ipv4",
    "    udp: true",
    "  - name: Ruijie",
    "    type: ruijie",
    "    server: 1.2.3.4",
    "    port: 8445",
    "rules:",
    "  - MATCH,DIRECT",
  ].join("\n");

  const built = [
    "capture:",
    "  mode: process-tun",
    "  processes:",
    "    - ghostty",
    "",
    "dns:",
    "  enable: true",
    "  prefer-h3: true",
    "",
    "proxies:",
    "  - name: Tailscale",
    "    type: tailscale",
    "    accept-routes: true",
    "    hostname: Macmini",
    "    ip-version: ipv4",
    "    udp: true",
    "",
    "  - name: Ruijie",
    "    type: ruijie",
    "    server: 1.2.3.4",
    "    port: 8445",
    "    username: alice",
    "    password: secret",
    "",
    "  - name: GIA",
    "    type: vless",
    "    ip-version: ipv4",
    "    udp: true",
    "",
    "rules:",
    "  - DOMAIN,extra.example,DIRECT",
    "  - MATCH,DIRECT",
  ].join("\n");

  const override = [
    "capture:",
    "  mode: process-tun",
    "  processes:",
    "    - ghostty",
    "dns:",
    "  prefer-h3: true",
    "prepend-proxies:",
    "  - name: Tailscale",
    "    type: tailscale",
    "    accept-routes: true",
    "    hostname: Macmini",
    "    ip-version: ipv4",
    "    udp: true",
    "  - name: Ruijie",
    "    type: ruijie",
    "    server: 1.2.3.4",
    "    port: 8445",
    "    username: alice",
    "    password: secret",
    "patch-proxies:",
    "  GIA:",
    "    ip-version: ipv4",
    "prepend-rules:",
    "  - DOMAIN,extra.example,DIRECT",
  ].join("\n");

  const lines = findOverriddenLines(built, override, base);
  const builtArr = built.split("\n");
  const marked = [...lines].sort((a, b) => a - b).map((i) => builtArr[i].trim());
  assert.deepEqual(marked, [
    "capture:",
    "mode: process-tun",
    "processes:",
    "- ghostty",
    "prefer-h3: true",
    "hostname: Macmini",
    "username: alice",
    "password: secret",
    "ip-version: ipv4",
    "- DOMAIN,extra.example,DIRECT",
  ]);
  assert.deepEqual(toLineRanges(new Set([0, 1, 2, 3, 6, 9])), [
    { start: 0, count: 4 },
    { start: 6, count: 1 },
    { start: 9, count: 1 },
  ]);

  const appendOverride = override.replace("prepend-proxies:", "append-proxies:");
  const appendMarked = [...findOverriddenLines(built, appendOverride, base)].sort((a, b) => a - b).map((i) => builtArr[i].trim());
  assert.deepEqual(appendMarked, marked);
});
