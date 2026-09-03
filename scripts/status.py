import sys,re
task,status,commit=sys.argv[1],sys.argv[2],(sys.argv[3] if len(sys.argv)>3 else '')
p='STATUS.md'; lines=open(p).read().split('\n')
for i,l in enumerate(lines):
    if l.startswith('| '+task+' '):
        c=l.split('|')
        c[3]=' '+status+' '
        if commit: c[4]=' '+commit+' '
        lines[i]='|'.join(c)
open(p,'w').write('\n'.join(lines))
