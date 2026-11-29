import re

src = open('amiya.html', encoding='utf-8').read()

print('=== 1. single file / inline CSS ===')
print('<style> blocks:', len(re.findall(r'<style\b', src, re.I)))
print('<link rel=stylesheet>:', len(re.findall(r'<link[^>]+stylesheet', src, re.I)))
print('@import:', len(re.findall(r'@import', src, re.I)))
print('external .css refs:', re.findall(r'[\w./-]+\.css', src))
print('inline style= attrs:', len(re.findall(r'\sstyle\s*=', src, re.I)))

print()
print('=== 2. black on white ===')
for m in re.finditer(r'(html|body)\s*\{[^}]*\}', src, re.I):
    print(repr(m.group(0)))

print()
print('=== 3. required facts ===')
checks = {
    'Cautus': 'Cautus',
    'Cautus zh 卡特斯': '卡特斯',
    'Caster': 'Caster',
    'Caster zh 术师': '术师',
    'Rhodes Island': 'Rhodes Island',
    'Rhodes Island zh 罗德岛': '罗德岛',
    'CV ja name Tomoyo Kurosawa': 'Tomoyo Kurosawa',
    'CV ja zh 黒沢ともよ': '黒沢ともよ',
    'CV zh name Tao Dian': 'Tao Dian',
    'CV zh zh 陶典': '陶典',
}
for label, needle in checks.items():
    print(f'{label:32} {needle!r:22} -> {needle in src}')

print()
print('=== 4. footer external links ===')
foot = re.search(r'<footer\b.*?</footer>', src, re.I | re.S)
if not foot:
    print('NO <footer> FOUND')
else:
    links = re.findall(r'<a\s[^>]*href="(https://[^"]+)"', foot.group(0), re.I)
    print('count:', len(links))
    for l in links:
        print('  ', l)
    print('all https:', all(l.startswith('https://') for l in links))
