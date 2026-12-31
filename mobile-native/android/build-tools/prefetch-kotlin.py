"""Warm only missing pinned Kotlin compiler JARs from Maven Central."""
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from urllib.request import urlopen
import hashlib,xml.etree.ElementTree as E,uuid
ROOT=Path(__file__).resolve().parents[1]
CACHE=ROOT/'.build-maven-cache'
GRADLE=ROOT.parents[1]/'dist/.gradle-mobile/caches/modules-2/files-2.1'
NS={'m':'http://maven.apache.org/POM/4.0.0'}
items=set()
for file in CACHE.iterdir():
    try:
        doc=E.fromstring(file.read_bytes())
        group=doc.findtext('m:groupId',namespaces=NS)
        artifact=doc.findtext('m:artifactId',namespaces=NS)
        version=doc.findtext('m:version',namespaces=NS)
        if group=='org.jetbrains.kotlin' and artifact and version and not (GRADLE/group/artifact/version).is_dir():items.add((group,artifact,version))
    except Exception:pass
def fetch(item):
    group,artifact,version=item
    path=group.replace('.','/')+'/'+artifact+'/'+version+'/'+artifact+'-'+version+'.jar'
    target=CACHE/hashlib.sha256(('/central/'+path).encode()).hexdigest()
    if target.is_file():return
    with urlopen('https://repo.maven.apache.org/maven2/'+path,timeout=90) as reply:data=reply.read(128*1024*1024+1)
    if len(data)>128*1024*1024:raise ValueError('too large')
    with urlopen('https://repo.maven.apache.org/maven2/'+path+'.sha256',timeout=30) as reply:expected=reply.read(512).decode().strip().split()[0]
    assert hashlib.sha256(data).hexdigest()==expected
    partial=target.with_suffix('.'+uuid.uuid4().hex+'.partial');partial.write_bytes(data);partial.replace(target)
    print(artifact,len(data),'verified',flush=True)
with ThreadPoolExecutor(max_workers=6) as workers:list(workers.map(fetch,sorted(items)))
