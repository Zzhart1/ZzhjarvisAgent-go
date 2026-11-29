import io, re

s = io.open('amiya.html', encoding='utf-8').read()

old = '\u9ed1\u6cfd\u670b\u53cb'   # hei ze peng you (wrong)
new = '\u9ed1\u6cfd\u670b\u4e16'   # hei ze peng shi (correct)

print('old_present:', old in s)
print('new_present:', new in s)

for line in s.splitlines():
    if 'Tomoyo Kurosawa' in line:
        print('cv_row:', line.strip())

links = re.findall(r'href="(https://[^"]+)"', s)
print('https_link_count:', len(links))
for l in links:
    print('  ', l)
