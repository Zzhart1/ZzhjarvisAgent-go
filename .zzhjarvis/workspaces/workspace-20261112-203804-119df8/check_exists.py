import os
p = 'index.html'
print('exists:', os.path.isfile(p))
print('size:', os.path.getsize(p) if os.path.isfile(p) else 0)
