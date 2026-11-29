import io
import re
import sys
from html.parser import HTMLParser

s = io.open('amiya.html', encoding='utf-8').read()

checks = []
def chk(name, cond):
    checks.append((name, bool(cond)))

chk('meta charset utf-8', '<meta charset="utf-8">' in s)
chk('viewport meta', 'name="viewport"' in s)
m = re.search(r'<title>(.*?)</title>', s, re.S)
chk('title contains Amiya', m and 'Amiya' in m.group(1))
chk('no external stylesheet link', not re.search(r'<link[^>]+stylesheet', s, re.I))
chk('no script tags', not re.findall(r'<script', s, re.I))
chk('no img tags', not re.findall(r'<img', s, re.I))
chk('exactly one style block', len(re.findall(r'<style', s, re.I)) == 1)
chk('style block in head', bool(re.search(r'<head>.*?<style.*?</style>.*?</head>', s, re.S)))
chk('white background', '#ffffff' in s)
chk('black text', '#000000' in s)
chk('max-width 800px', 'max-width: 800px' in s)
chk('footer element', '<footer>' in s and '</footer>' in s)
chk('sources heading', '参考来源 / Sources' in s)
chk('web_search note', 'web_search' in s)
chk('基本设定 heading', '基本设定' in s)

anchors = re.findall(r'<a\s[^>]*href="(https://[^"]+)"[^>]*>', s)
chk('>=4 external anchors', len(anchors) >= 4)
chk('all anchors target=_blank', s.count('target="_blank"') == len(anchors))
chk('all anchors rel=noopener', s.count('rel="noopener"') == len(anchors))

for url in ['https://prts.wiki/w/阿米娅',
            'https://arknights.fandom.com/wiki/Amiya',
            'https://ak.hypergryph.com/',
            'https://zh.moegirl.org.cn/阿米娅']:
    chk('anchor ' + url, url in anchors)

for field in ['卡特斯', 'Cautus', '术师', 'Caster', '近卫', 'Guard',
              '罗德岛', 'Rhodes Island', '黑泽朋友', 'Tomoyo Kurosawa', '陶典']:
    chk('field ' + field, field in s)

chk('4 dt entries', s.count('<dt>') == 4)
chk('4 dd entries', s.count('<dd>') == 4)
chk('2-3 intro paragraphs', 2 <= len(re.findall(r'<p>', s.split('<footer>')[0])) <= 4)

# tag balance check
class P(HTMLParser):
    VOID = {'meta', 'br', 'hr', 'link', 'img', 'input'}
    def __init__(self):
        HTMLParser.__init__(self)
        self.stack = []
        self.errors = []
    def handle_starttag(self, tag, attrs):
        if tag not in self.VOID:
            self.stack.append(tag)
    def handle_endtag(self, tag):
        if not self.stack:
            self.errors.append('extra </%s>' % tag)
        elif self.stack[-1] != tag:
            self.errors.append('mismatch: expected </%s> got </%s>' % (self.stack[-1], tag))
            if tag in self.stack:
                while self.stack and self.stack.pop() != tag:
                    pass
        else:
            self.stack.pop()

p = P()
p.feed(s)
chk('tags balanced', not p.errors and not p.stack)
if p.errors or p.stack:
    print('TAG ERRORS:', p.errors, 'unclosed:', p.stack)

fails = [n for n, ok in checks if not ok]
for n, ok in checks:
    print(('PASS  ' if ok else 'FAIL  ') + n)
print('---')
print('anchors found:', len(anchors))
for a in anchors:
    print('  ', a)
print('---')
print('RESULT:', 'ALL PASS' if not fails else 'FAILURES: %s' % fails)
sys.exit(0 if not fails else 1)
