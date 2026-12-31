"""Run the actual Kotlin clients against three shared loopback-only fixtures."""
from pathlib import Path
import argparse,json,os,subprocess,sys
ROOT=Path(__file__).resolve().parents[1]
sys.path.insert(0,str(ROOT.parent/'tests'))
from mock_server import NativeMobileMock

parser=argparse.ArgumentParser(description=__doc__)
parser.add_argument('--init-script',type=Path)
parser.add_argument('--offline',action='store_true')
args=parser.parse_args()
env=os.environ.copy()
env.setdefault('JAVA_HOME','C:/Program Files/Java/jdk-17')
env.setdefault('GRADLE_USER_HOME',str(ROOT.parents[1]/'dist/.gradle-mobile'))
state=ROOT/'.build-native-http-fixture.json'
with NativeMobileMock(fail_edge_once=True) as fixture:
    state.write_text(json.dumps(fixture.fixture_config()),encoding='utf-8')
    env['XCSAVE_NATIVE_MOCK_CONFIG']=str(state)
    command=[str(ROOT/'gradlew.bat'),'--no-daemon',':app:testDebugUnitTest','--tests','fun.xcsave.mobile.*ContractTest','--max-workers=2']
    if args.offline:command.append('--offline')
    if args.init_script:command.extend(['--init-script',str(args.init_script.resolve())])
    result=subprocess.run(command,cwd=ROOT,env=env)
    assert fixture.state.credential_violations==0
    state.unlink(missing_ok=True)
    raise SystemExit(result.returncode)
