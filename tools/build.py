"""Build a portable SatLink package. Run from any directory."""
from pathlib import Path
from zipfile import ZipFile,ZIP_DEFLATED,ZIP_STORED
from subprocess import run
import hashlib,os,re,sys,io
base=Path(__file__).resolve().parents[1]
os.chdir(base)
source=Path('desktop')
logos=source/'ui/logos'
logos.mkdir(exist_ok=True)
with ZipFile('android/UT4B_V2.apk') as z:
 for name in z.namelist():
  if re.fullmatch(r'assets/channel_icons/\d+_\d+_\d+\.webp',name):
   (logos/Path(name).name).write_bytes(z.read(name))
if '--assets-only' in sys.argv:sys.exit(0)
Path('dist').mkdir(exist_ok=True)
Path('downloads').mkdir(exist_ok=True)
media=Path('dist/ffmpeg.exe')
if not media.exists():
 run([sys.executable,'-m','pip','download','--platform','win_amd64','--only-binary=:all:','--no-deps','imageio-ffmpeg==0.6.0','-d','dist'],check=True)
 with ZipFile('dist/imageio_ffmpeg-0.6.0-py3-none-win_amd64.whl') as f:
  media.write_bytes(f.read('imageio_ffmpeg/binaries/ffmpeg-win-x86_64-v7.1.exe'))
if hashlib.sha256(media.read_bytes()).hexdigest()!='2ce797a0f88d7f067180338fb227f7b1928ea727bd9a4d7a1d022f7c52af71a3':raise ValueError('Unexpected FFmpeg build')
run(['go','build','-buildvcs=false','-trimpath','-ldflags','-s -w -H=windowsgui','-o','../dist/program.exe','.'],cwd=source,env=dict(os.environ,GOOS='windows',GOARCH='amd64',CGO_ENABLED='0'),check=True)
run(['node','exe.mjs'],cwd='tools',check=True)
buf=io.BytesIO()
with ZipFile(buf,'w',compression=ZIP_DEFLATED) as z:
 for p in sorted(source.rglob('*')):
  if p.is_file() and p.suffix in ('.go','.mod','.js','.html','.svg','.css','.woff2','.webp'):
   z.write(p,p.relative_to(source))
 z.write('tools/Build.txt','Build.txt')
dest=Path('downloads/SatLink-Desktop-1.1-Windows-x64.zip')
with ZipFile(dest,'w',compression=ZIP_DEFLATED) as z:
 for p in ['dist/SatLink-Desktop.exe','Readme-ar.txt']:z.write(p,'SatLink/'+Path(p).name)
 z.write(media,'SatLink/media/ffmpeg.exe')
 z.writestr('SatLink/support/Source.zip',buf.getvalue(),compress_type=ZIP_STORED)
 for f in sorted(Path('support/licenses').glob('*.txt')):z.write(f,'SatLink/'+str(f))
with ZipFile(dest) as z:
 if z.testzip():raise ValueError('Invalid ZIP')
print(dest,hashlib.sha256(dest.read_bytes()).hexdigest())
