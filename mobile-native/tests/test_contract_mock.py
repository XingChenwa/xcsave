"""Test the test double's fidelity and cross-service isolation, never production."""
import hashlib
import io
import json
from pathlib import Path
import unittest
from urllib.error import HTTPError
from urllib.request import Request, urlopen
import zipfile

from mock_server import CHUNK_SIZE, HUB_TOKEN, JOB_ID, NativeMobileMock, NEXUS_TOKEN, SAVE_ID, TEST_CODE, TEST_PASSWORD


class ContractTests(unittest.TestCase):
    def setUp(self):
        self.mock = NativeMobileMock().__enter__()
        self.addCleanup(self.mock.__exit__)

    def request(self, service, path, body=None, method=None, headers=None):
        headers = dict(headers or {})
        if isinstance(body, dict):
            body = json.dumps(body).encode()
            headers['Content-Type'] = 'application/json'
        request = Request(self.mock.addresses[service] + path, data=body, method=method, headers=headers)
        try:
            response = urlopen(request, timeout=4)
        except HTTPError as error:
            response = error
        with response:
            data = response.read()
            value = json.loads(data) if data and response.headers.get('Content-Type', '').startswith('application/json') else data
            return response.code, value, response.headers

    def login(self):
        code, value, _ = self.request('hub', '/v2/auth/password/login', {'email': 'native@example.invalid', 'password': TEST_PASSWORD})
        self.assertEqual(code, 200)
        self.assertEqual(len(value['token']), 43)
        return {'Authorization': 'Bearer ' + value['token']}

    def authorize_nexus(self):
        code, device, _ = self.request('nexus', '/device/start', {'app': 'xcsaveps5', 'device': 'native-test', 'remember': False})
        self.assertEqual(code, 200)
        self.assertEqual(device['interval'], 3)
        code, pending, _ = self.request('nexus', '/device/token', {'device_code': device['device_code']})
        self.assertEqual(pending['state'], 'pending')
        code, approved, _ = self.request('nexus', '/device/token', {'device_code': device['device_code']})
        self.assertEqual(approved['state'], 'approved')
        return approved['token']

    def challenge(self, purpose, headers=None):
        code, challenge, _ = self.request('hub', '/v2/auth/email/code', {'email': 'native@example.invalid', 'purpose': purpose}, headers=headers)
        self.assertEqual(code, 200)
        self.assertEqual(challenge['retryAfter'], 60)
        self.assertNotIn('code', challenge)
        return challenge['challengeId']

    def upload(self, token):
        # Ordinary multipart text fixture, not a game operation or save file.
        content = (b'--contract\r\nContent-Disposition: form-data; name="files"; filename="test.txt"\r\n'
                   b'Content-Type: text/plain\r\n\r\n' + b'x' * (CHUNK_SIZE + 500) + b'\r\n--contract--\r\n')
        headers = {'X-Worker-Key': token}
        code, upload, _ = self.request('nexus', '/slot/api/v1/jobs/uploads/init', {
            'total_size': len(content), 'sha256': hashlib.sha256(content).hexdigest(), 'content_type': 'multipart/form-data; boundary=contract'}, headers=headers)
        self.assertEqual(code, 200)
        self.assertEqual(upload['chunk_size'], CHUNK_SIZE)
        for index, offset in enumerate(range(0, len(content), CHUNK_SIZE)):
            path = f'/slot/api/v1/jobs/uploads/chunk/{index}?upload_id=' + upload['upload_id']
            chunk = content[offset:offset + CHUNK_SIZE]
            code, _, _ = self.request('nexus', path, chunk, headers={**headers, 'Content-Type': 'application/octet-stream'})
            self.assertEqual(code, 200)
        code, job, _ = self.request('nexus', '/slot/api/v1/jobs/uploads/complete?upload_id=' + upload['upload_id'], b'', headers=headers)
        self.assertEqual((code, job['job_id']), (200, JOB_ID))
        return headers, upload, content

    def test_account_session_shape_and_logout(self):
        code, caps, _ = self.request('hub', '/v2/auth/capabilities')
        self.assertEqual(code, 200)
        self.assertEqual(caps['minimumPasswordLength'], 12)
        self.assertTrue(caps['emailDeliveryReady'])
        self.assertEqual(self.request('hub', '/v2/auth/me')[0], 401)
        headers = self.login()
        code, me, _ = self.request('hub', '/v2/auth/me', headers=headers)
        self.assertEqual(code, 200)
        self.assertEqual(set(me), {'user', 'permissions'})
        self.assertIsInstance(me['user']['id'], str)
        self.assertNotIn('signedIn', me)
        code, value, _ = self.request('hub', '/v2/auth/logout', {}, headers=headers)
        self.assertEqual(value, {'signedIn': False})
        self.assertEqual(self.request('hub', '/v2/auth/me', headers=headers)[0], 401)

    def test_wrong_login_and_unknown_fields_are_rejected(self):
        code, value, _ = self.request('hub', '/v2/auth/password/login', {'email': 'native@example.invalid', 'password': 'wrong'})
        self.assertEqual(code, 401)
        self.assertEqual(set(value), {'error'})
        code, _, _ = self.request('hub', '/v2/auth/password/login', {'email': 'native@example.invalid', 'password': TEST_PASSWORD, 'fakeSuccess': True})
        self.assertEqual(code, 400)

    def test_email_challenge_purpose_single_use_and_registration_terms(self):
        challenge = self.challenge('register')
        request = {'challengeId': challenge, 'code': TEST_CODE, 'name': '测试', 'password': TEST_PASSWORD, 'acceptedTerms': False}
        self.assertEqual(self.request('hub', '/v2/auth/password/register', request)[0], 400)
        request['acceptedTerms'] = True
        self.assertEqual(self.request('hub', '/v2/auth/password/register', request)[0], 200)
        self.assertEqual(self.request('hub', '/v2/auth/password/register', request)[0], 400)
        wrong_purpose = self.challenge('password-reset')
        code, _, _ = self.request('hub', '/v2/auth/email/verify', {'challengeId': wrong_purpose, 'code': TEST_CODE, 'purpose': 'login', 'name': '', 'acceptedTerms': False})
        self.assertEqual(code, 400)

    def test_email_login_delete_requires_independent_confirmed_challenge(self):
        challenge = self.challenge('login')
        code, session, _ = self.request('hub', '/v2/auth/email/verify', {'challengeId': challenge, 'code': TEST_CODE, 'purpose': 'login', 'name': '', 'acceptedTerms': False})
        self.assertEqual(code, 200)
        headers = {'Authorization': 'Bearer ' + session['token']}
        delete = self.challenge('delete', headers)
        request = {'challengeId': delete, 'code': TEST_CODE, 'confirm': False}
        self.assertEqual(self.request('hub', '/v2/auth/account', request, method='DELETE', headers=headers)[0], 400)
        request['confirm'] = True
        self.assertEqual(self.request('hub', '/v2/auth/account', request, method='DELETE', headers=headers)[:2], (200, {'deleted': True}))
        self.assertEqual(self.request('hub', '/v2/auth/me', headers=headers)[0], 401)

    def test_password_reset_does_not_delete_nexus_session(self):
        headers = self.login()
        token = self.authorize_nexus()
        challenge = self.challenge('password-reset')
        code, value, _ = self.request('hub', '/v2/auth/password/reset', {'challengeId': challenge, 'code': TEST_CODE, 'password': TEST_PASSWORD})
        self.assertEqual(value, {'updated': True})
        self.assertEqual(self.request('hub', '/v2/auth/me', headers=headers)[0], 401)
        self.assertEqual(self.request('nexus', '/me', headers={'Authorization': 'Bearer ' + token})[0], 200)

    def test_community_bare_array_and_authenticated_digest_download(self):
        code, saves, _ = self.request('hub', '/v2/saves')
        self.assertIsInstance(saves, list)
        item = saves[0]
        self.assertEqual(self.request('hub', '/v2/saves?mine=1')[0], 401)
        path = '/v2/saves/' + item['id'] + '/download'
        self.assertEqual(self.request('hub', path)[0], 401)
        code, archive, headers = self.request('hub', path, headers=self.login())
        self.assertEqual(code, 200)
        self.assertEqual(len(archive), item['size'])
        self.assertEqual(hashlib.sha256(archive).hexdigest(), item['digest'])
        with zipfile.ZipFile(io.BytesIO(archive)) as bundle:
            self.assertEqual(bundle.namelist(), ['CONTRACT-TEST-ONLY.txt'])
        self.assertEqual(self.request('hub', '/v2/saves/' + SAVE_ID)[0], 404)

    def test_nexus_authorization_renewal_and_job_header_are_distinct(self):
        token = self.authorize_nexus()
        self.assertEqual(self.request('nexus', '/me', headers={'Authorization': 'Bearer ' + token})[0], 200)
        self.assertEqual(self.request('nexus', '/slot/api/v1/jobs/' + JOB_ID, headers={'Authorization': 'Bearer ' + token})[0], 401)
        code, value, _ = self.request('nexus', '/renew', {}, headers={'Authorization': 'Bearer ' + token})
        self.assertEqual(code, 200)
        self.assertNotEqual(value['token'], token)
        self.assertEqual(self.request('nexus', '/me', headers={'Authorization': 'Bearer ' + token})[0], 401)
        self.assertEqual(self.request('nexus', '/me', headers={'Authorization': 'Bearer ' + value['token']})[0], 200)

    def test_chunked_upload_identity_and_processing_result(self):
        headers, upload, content = self.upload(self.authorize_nexus())
        first_chunk = '/slot/api/v1/jobs/uploads/chunk/0?upload_id=' + upload['upload_id']
        # The same byte-identical chunk may be safely repeated, a changed one cannot.
        self.assertEqual(self.request('nexus', first_chunk, content[:CHUNK_SIZE], headers=headers)[0], 200)
        self.assertEqual(self.request('nexus', first_chunk, b'y' * CHUNK_SIZE, headers=headers)[0], 409)
        path = '/slot/api/v1/jobs/' + JOB_ID
        self.assertEqual(self.request('nexus', path + '/result', headers=headers)[0], 202)
        self.assertEqual(self.request('nexus', path, headers=headers)[1]['status'], 'processing')
        self.assertEqual(self.request('nexus', path, headers=headers)[1]['status'], 'done')
        code, result, result_headers = self.request('nexus', path + '/result', headers=headers)
        self.assertEqual(hashlib.sha256(result).hexdigest(), self.mock.state.digest)
        code, empty, metadata = self.request('nexus', path + '/result', method='HEAD', headers=headers)
        self.assertEqual((code, empty), (200, b''))
        self.assertEqual(metadata['ETag'], result_headers['ETag'])

    def test_cross_service_credentials_are_rejected(self):
        self.login()
        self.authorize_nexus()
        self.assertEqual(self.request('nexus', '/me', headers={'Authorization': 'Bearer ' + HUB_TOKEN})[0], 403)
        self.assertEqual(self.request('hub', '/v2/auth/me', headers={'Authorization': 'Bearer ' + NEXUS_TOKEN})[0], 403)
        self.assertEqual(self.request('cdn', '/_sgx/r/' + 'a' * 64, headers={'X-Worker-Key': NEXUS_TOKEN})[0], 403)
        self.assertEqual(self.mock.state.credential_violations, 3)

    def test_cdn_proof_metadata_and_credential_free_request(self):
        headers, _, _ = self.upload(self.authorize_nexus())
        path = '/slot/api/v1/jobs/' + JOB_ID
        self.request('nexus', path, headers=headers)
        self.request('nexus', path, headers=headers)
        _, _, metadata = self.request('nexus', path + '/result', method='HEAD', headers=headers)
        code, ticket, _ = self.request('nexus', '/slot/api/v1/jobs/edge-ticket', b'', headers={**headers, 'X-SG-Path': '/api/v1/jobs/' + JOB_ID + '/result', 'X-SG-Size': '0'})
        self.assertEqual(code, 200)
        code, result, edge = self.request('cdn', '/_sgx/r/' + ticket['ticket'])
        self.assertEqual(code, 200)
        self.assertEqual(edge['X-SG-Proof'], ticket['proof'])
        self.assertIn('no-store', edge['Cache-Control'])
        self.assertEqual(edge['ETag'], metadata['ETag'])
        self.assertEqual(len(result), int(metadata['Content-Length']))
        self.assertEqual(self.mock.state.credential_violations, 0)

    def test_missing_mobile_modules_never_fall_back_to_desktop(self):
        for system in ('ios', 'android'):
            code, catalog, _ = self.request('hub', '/v2/modules?runtime=native&os=' + system + '&arch=arm64')
            self.assertEqual((code, catalog), (200, {'schemaVersion': 1, 'modules': []}))
        self.assertEqual(self.request('hub', '/v2/modules?runtime=native&os=windows&arch=arm64')[0], 400)

    def test_documented_endpoints_and_limits_have_repository_evidence(self):
        contract = json.loads((Path(__file__).parents[1] / 'contracts/api-contract.json').read_text(encoding='utf-8'))
        root = Path(__file__).parents[2]
        self.assertTrue(all((root / source).is_file() for source in contract['evidence']))
        self.assertEqual(contract['limits']['localFileImportBytes'], 512 << 20)
        self.assertEqual(contract['limits']['saveNexusResultBytes'], 1 << 30)
        self.assertIsNone(contract['authentication']['hubRefreshEndpoint'])


if __name__ == '__main__':
    unittest.main()
