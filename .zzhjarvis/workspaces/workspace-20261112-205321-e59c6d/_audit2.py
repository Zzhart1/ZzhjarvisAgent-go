import re, io

src = open('amiya.html', encoding='utf-8').read()
out = io.StringIO()
p = lambda *a: print(*a, file=out)

p('=== 3. required facts (CJK-safe) ===')
checks = [
    ('race EN Cautus', 'Cautus'),
    ('race ZH 卡特斯', '卡特斯'),
    ('class EN Caster', 'Caster'),
    ('class ZH 术师', '术师'),
    ('org EN Rhodes Island', 'Rhodes Island'),
    ('org ZH 罗德岛', '罗德岛'),
    ('CV ja EN Tomoyo Kurosawa', 'Tomoyo Kurosawa'),
    ('CV ja JA 黒沢ともよ', '黒沢ともよ'),
    ('CV zh EN Tao Dian', 'Tao Dian'),
    ('CV zh ZH 陶典', '陶典'),
]
for label, needle in checks:
    p(f'{label:28} -> {needle in src}')

p('')
p('=== CV row as rendered ===')
m = re.search(r'<th[^>]*>\s*CV\s*</th>\s*<td>(.*?)</td>', src, re.S | re.I)
p(repr(m.group(1).strip()) if m else 'CV row not found')

p('')
p('=== footer links (decoded) ===')
foot = re.search(r'<footer\b.*?</footer>', src, re.I | re.S).group(0)
for l in re.findall(r'href="(https://[^"]+)"', foot):
    p('  ', l)

p('')
p('=== suspicious / typo scan ===')
for bad in ['黑泽朋友', 'Kurosawa', '黒沢']:
    p(f'{bad!r} present -> {bad in src}')

open('_audit_out.txt', 'w', encoding='utf-8').write(out.getvalue())
print('written')
