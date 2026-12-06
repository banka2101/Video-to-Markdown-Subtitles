"""Create clean source/release archives; never traverse model or user data directories."""
from pathlib import Path
import hashlib, json, shutil, zipfile

root=Path(__file__).resolve().parent
out=root/'release'
out.mkdir(exist_ok=True)
binary=root/'.build'/'QwenSubtitle-release.exe'
if not binary.is_file(): raise SystemExit('Build .build/QwenSubtitle-release.exe first')
docs=['README.md','README.en.md','AGENT_CLI.md','MODELS.md','Prepare-Model.ps1','LICENSE']
release_zip=out/'VideoToMarkdown-windows-x64.zip'
with zipfile.ZipFile(release_zip,'w',zipfile.ZIP_DEFLATED,compresslevel=5) as archive:
    archive.write(binary,'VideoToMarkdown.exe')
    for file in sorted((root/'hotwords').glob('*.txt')): archive.write(file,file.relative_to(root).as_posix())
    for name in docs: archive.write(root/name,name)
    archive.write(root/'MODELS.md','models/README.md')
    for img in sorted((root/'docs'/'images').glob('*.png')): archive.write(img,img.relative_to(root).as_posix())
    for folder in ['runtime','licenses']:
        for file in sorted((root/'portable'/folder).rglob('*')):
            if file.is_file(): archive.write(file,str(file.relative_to(root/'portable')).replace('\\','/'))
    names=archive.namelist()
    assert 'VideoToMarkdown.exe' in names and not any(name.startswith(('.runtime/','exports/')) or name.endswith(('.gguf','.onnx','.mp4','.part')) for name in names)
source_zip=out/'VideoToMarkdown-source.zip'
with zipfile.ZipFile(source_zip,'w',zipfile.ZIP_DEFLATED) as archive:
    files=list((root/'hotwords').glob('*.txt'))+list(root.glob('*.go'))+[root/name for name in ['go.mod','.gitignore','build.ps1','package_release.py','make_icon.py','gen_abi.py','app_windows_amd64.syso',*docs]]
    files+=list((root/'docs'/'images').glob('*.png'))+list((root/'web').rglob('*'))+list((root/'portable'/'licenses').rglob('*'))
    for file in sorted(set(files)):
        if not file.is_file(): continue
        relative=file.relative_to(root)
        if relative.parts[:2]==('portable','licenses'): relative=Path('licenses')/file.name
        archive.write(file,str(relative).replace(chr(92),'/'))
parts=[]
with zipfile.ZipFile(release_zip) as full:
    for letter in ('A','B'):
        path=out/f'VideoToMarkdown-windows-x64-{letter}.zip'
        with zipfile.ZipFile(path,'w',zipfile.ZIP_DEFLATED,compresslevel=5) as part:
            for name in full.namelist():
                if (name=='runtime/ffmpeg.exe')==(letter=='B'):
                    part.writestr(name,full.read(name))
        assert path.stat().st_size < 100_000_000
        parts.append(path)
hashes={file.name:hashlib.sha256(file.read_bytes()).hexdigest() for file in [release_zip,source_zip,*parts]}
(out/'SHA256SUMS.json').write_text(json.dumps(hashes,indent=2),encoding='utf-8')
print(json.dumps({file.name:file.stat().st_size for file in [release_zip,source_zip,*parts]},ensure_ascii=False))
