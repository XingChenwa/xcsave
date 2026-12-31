"""Read public API shapes only; no login, uploads, code emails or save content."""
import argparse
import datetime
import json
from pathlib import Path
from urllib.error import HTTPError
from urllib.request import Request, urlopen

BASE = 'https://api.xcsave.fun/v2'
ENDPOINTS = ['/auth/capabilities', '/saves', '/modules?runtime=native&os=android&arch=arm64',
             '/modules?runtime=native&os=ios&arch=arm64', '/auth/me']


def observe():
    result = {'kind': 'public-read-only-schema-observation',
              'observedAt': datetime.datetime.now(datetime.timezone.utc).isoformat(),
              'base': BASE, 'containsCredentials': False, 'containsSaveContents': False, 'requests': []}
    for endpoint in ENDPOINTS:
        request = Request(BASE + endpoint, headers={'User-Agent': 'xcsave/1.0.69 NativeMigrationContract'})
        try:
            response = urlopen(request, timeout=25)
        except HTTPError as error:
            response = error
        with response:
            raw = response.read(8 * 1024 * 1024 + 1)
            if len(raw) > 8 * 1024 * 1024:
                raise RuntimeError('Public response exceeds observation limit')
            data = json.loads(raw)
            row = {'path': endpoint, 'status': response.code, 'shape': type(data).__name__}
            if isinstance(data, list):
                row.update({'count': len(data), 'firstItemFields': {key: type(value).__name__ for key, value in data[0].items()} if data else {}})
            elif endpoint == '/auth/capabilities':
                row['capabilities'] = data
            elif endpoint.startswith('/modules'):
                row.update({'schemaVersion': data.get('schemaVersion'), 'moduleCount': len(data.get('modules', []))})
            else:
                row['fields'] = list(data)
            result['requests'].append(row)
    return result


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    observation = observe()
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(json.dumps(observation, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    print(json.dumps(observation, ensure_ascii=False))
