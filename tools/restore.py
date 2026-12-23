"""Restore the original APK and desktop ZIP from the verified repository parts."""
from pathlib import Path
import hashlib, shutil
root=Path(__file__).resolve().parents[1]
for line in (root/'SHA256SUMS').read_text().splitlines():
    expected,rel=line.split()
    dest=root/rel
    dest.parent.mkdir(exist_ok=True)
    if dest.exists():
        if hashlib.sha256(dest.read_bytes()).hexdigest()!=expected:
            raise FileExistsError(f"Refusing to replace modified file {dest}")
        continue
    temp=dest.with_suffix(dest.suffix+'.tmp')
    with temp.open('wb') as out:
        for part in sorted((root/'packages').glob(dest.name+'.???')):
            with part.open('rb') as src:shutil.copyfileobj(src,out)
    if hashlib.sha256(temp.read_bytes()).hexdigest()!=expected:
        raise ValueError(f"Incomplete or invalid parts for {rel}")
    temp.replace(dest)
    print(rel)
