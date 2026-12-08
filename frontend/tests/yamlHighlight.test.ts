import test from "node:test";
import assert from "node:assert/strict";
import { highlightYaml, parseOutline } from "../src/yamlHighlight.ts";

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
