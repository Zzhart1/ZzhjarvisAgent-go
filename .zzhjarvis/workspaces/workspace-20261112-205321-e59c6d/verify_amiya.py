# -*- coding: utf-8 -*-
"""Verify amiya.html against the content spec."""
import os
import re
import sys

PATH = "amiya.html"
checks = []


def check(name, cond, detail=""):
    checks.append((name, bool(cond), detail))


if not os.path.isfile(PATH):
    print("FAIL: %s does not exist" % PATH)
    sys.exit(1)

with open(PATH, encoding="utf-8") as f:
    html = f.read()

size = os.path.getsize(PATH)

# --- head / meta ---
check('meta charset utf-8', '<meta charset="utf-8">' in html)
check('viewport meta', 'name="viewport"' in html and 'width=device-width' in html)
check('title exact', '<title>Amiya · 阿米娅 — 明日方舟</title>' in html)

# --- css ---
check('body background #ffffff', re.search(r'body\s*\{[^}]*background:\s*#ffffff', html, re.S))
check('body color #000000', re.search(r'body\s*\{[^}]*color:\s*#000000', html, re.S))
check('max-width 800px', re.search(r'body\s*\{[^}]*max-width:\s*800px', html, re.S))
check('margin auto', re.search(r'body\s*\{[^}]*margin:\s*0 auto', html, re.S))
check('line-height 1.7', re.search(r'body\s*\{[^}]*line-height:\s*1\.7', html, re.S))
check('sans-serif stack', 'sans-serif' in html)
check('footer border #eee', re.search(r'footer\s*\{[^}]*border-top:\s*1px solid #eee', html, re.S))
check('single <style> block', html.count('<style>') == 1 and html.count('</style>') == 1)

# --- no external resources / images ---
check('no <img> tags', '<img' not in html.lower())
check('no external stylesheet link', '<link' not in html.lower())
check('no <script>', '<script' not in html.lower())
check('no @import', '@import' not in html)

# --- body content ---
check('h1 阿米娅 (Amiya)', '<h1>阿米娅 (Amiya)</h1>' in html)
check('subtitle line', '《明日方舟》Arknights · 罗德岛公开领袖' in html)
check('h2 基本设定', '<h2>基本设定</h2>' in html)
check('h2 人物介绍', '<h2>人物介绍</h2>' in html)
check('dl or table present', ('<dl>' in html) or ('<table>' in html))

rows = [
    ('种族 (Race)', '卡特斯 (Cautus)'),
    ('职业 (Class)', '术师 (Caster)；另有近卫 (Guard) 形态'),
    ('所属组织 (Affiliation)', '罗德岛 (Rhodes Island)，公开领袖 / CEO'),
    ('CV', '日语 — 黑泽朋友 (Tomoyo Kurosawa)；中文 — 陶典'),
]
for label, value in rows:
    check('row: %s' % label, label in html and value in html)

# --- intro paragraphs ---
body_intro = html.split('<h2>人物介绍</h2>')[1].split('<footer>')[0]
paras = re.findall(r'<p>.*?</p>', body_intro, re.S)
check('2-3 intro paragraphs', 2 <= len(paras) <= 3, 'found %d' % len(paras))
for kw in ['罗德岛', '感染者', '博士', '戒指']:
    check('intro mentions %s' % kw, kw in body_intro)

# --- footer ---
check('<footer> present', '<footer>' in html and '</footer>' in html)
check('footer h2 参考来源 / Sources', '<h2>参考来源 / Sources</h2>' in html)

links = [
    'https://prts.wiki/w/阿米娅',
    'https://arknights.fandom.com/wiki/Amiya',
    'https://ak.hypergryph.com/',
    'https://zh.moegirl.org.cn/阿米娅',
]
footer = html.split('<footer>')[1]
for url in links:
    pat = r'<a href="%s" target="_blank" rel="noopener">' % re.escape(url)
    check('footer link %s' % url, re.search(pat, footer) is not None)

check('>=4 external links in footer', len(re.findall(r'<a href="https?://', footer)) >= 4,
      'found %d' % len(re.findall(r'<a href="https?://', footer)))

note = '注：本环境 web_search 不可用（缺少 API Key），以上为可核验的参考页面链接，具体设定请以官方与 Wiki 页面为准。'
check('note paragraph', '<p class="note">%s</p>' % note in html)

# --- report ---
failed = [c for c in checks if not c[1]]
print("file: %s  size: %d bytes" % (os.path.abspath(PATH), size))
print("-" * 60)
for name, ok, detail in checks:
    print("%s  %s%s" % ("PASS" if ok else "FAIL", name, ("  [%s]" % detail) if detail else ""))
print("-" * 60)
print("%d/%d checks passed" % (len(checks) - len(failed), len(checks)))
sys.exit(1 if failed else 0)
