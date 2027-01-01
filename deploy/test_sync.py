import hashlib
import hmac
import importlib.util
import json
import pathlib
import tempfile
import unittest

spec=importlib.util.spec_from_file_location('sync_service',pathlib.Path(__file__).with_name('sync-service.py'))
service=importlib.util.module_from_spec(spec);spec.loader.exec_module(service)

class SyncTests(unittest.TestCase):
    def test_signature_repository_branch_and_delete(self):
        secret=b'x'*32
        data={'repository':{'full_name':'ywainzh/obsidian-vault'},'ref':'refs/heads/main','after':'a'*40}
        def deliver(data,signature=None):
            body=json.dumps(data).encode()
            sig=signature or 'sha256='+hmac.new(secret,body,hashlib.sha256).hexdigest()
            return service.validate_delivery(secret,sig,body,'push')
        self.assertEqual(deliver(data),'a'*40)
        with self.assertRaises(ValueError):deliver(data,'sha256=bad')
        self.assertIsNone(deliver(dict(data,ref='refs/heads/other')))
        self.assertIsNone(deliver(dict(data,deleted=True)))
        self.assertIsNone(deliver(dict(data,repository={'full_name':'other/repo'})))

    def test_durable_queue_duplicate_and_push_during_build(self):
        with tempfile.TemporaryDirectory() as temp:
            p=pathlib.Path(temp);(p/'secret').write_bytes(b'x'*32)
            config={'state_file':str(p/'state.json'),'secret_file':str(p/'secret')}
            s=service.Sync(config);s.enqueue('a'*40,'delivery1')
            s.enqueue('b'*40,'delivery1');self.assertEqual(s.state['desired'],'a'*40)
            s.save(phase='build');s.enqueue('b'*40,'delivery2')
            self.assertEqual(s.state['phase'],'build')
            restarted=service.Sync(config)
            self.assertEqual(restarted.state['phase'],'queued')
            self.assertEqual(restarted.state['desired'],'b'*40)
            self.assertIn('delivery2',restarted.state['deliveries'])

if __name__=='__main__':unittest.main()
