import os

for root, dirs, files in os.walk('.'):
    dirs[:] = [d for d in dirs if d != '.zzhjarvis']
    for f in sorted(files):
        p = os.path.join(root, f)
        print(os.path.getsize(p), p)
