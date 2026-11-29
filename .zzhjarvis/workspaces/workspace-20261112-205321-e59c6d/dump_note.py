import io
s = io.open('amiya.html', encoding='utf-8').read()
i = s.find('<p class="note">')
j = s.find('</p>', i)
print(repr(s[i:j + 4]))
