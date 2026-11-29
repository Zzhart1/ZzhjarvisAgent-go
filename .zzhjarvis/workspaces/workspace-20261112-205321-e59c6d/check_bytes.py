import io

b = open('amiya.html', 'rb').read()
b.decode('utf-8')
print('valid utf-8: True')
print('bytes:', len(b))
print('BOM present:', b[:3] == b'\xef\xbb\xbf')

s = io.open('amiya.html', encoding='utf-8').read()
i = s.find('<footer>')
io.open('footer_dump.txt', 'w', encoding='utf-8').write(s[i:])
print('footer dumped')
