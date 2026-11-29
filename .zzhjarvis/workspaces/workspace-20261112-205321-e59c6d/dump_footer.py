import io
s = io.open('amiya.html', encoding='utf-8').read()
i = s.find('<footer>')
print(s[i - 300:])
