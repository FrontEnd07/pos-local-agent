import importlib.machinery
import importlib.util
import io
import json
import pathlib
import tempfile
import unittest
from unittest.mock import patch

loader = importlib.machinery.SourceFileLoader('lan_helper', str(pathlib.Path(__file__).with_name('pos-lan-helper')))
spec = importlib.util.spec_from_loader(loader.name, loader)
helper = importlib.util.module_from_spec(spec)
loader.exec_module(helper)

class LANTests(unittest.TestCase):
    def test_rejects_wrong_subnet(self):
        with self.assertRaises(ValueError):
            helper.validate({'mode':'static','address':'192.168.2.200/24','gateway':'192.168.50.1'})

    def test_apply_and_rollback(self):
        with tempfile.TemporaryDirectory() as directory:
            root = pathlib.Path(directory)
            target = root/'netplan.yaml'
            original = 'network:\n  version: 2\n  ethernets:\n    eth0:\n      addresses: [192.168.50.80/24]\n      dhcp4: false\n'
            target.write_text(original)
            request = {'mode':'static','address':'192.168.2.200/24','gateway':'192.168.2.1','dns':['8.8.8.8']}
            with patch.object(helper,'ROOT',root/'backup'), patch.object(helper,'TARGET',target), patch.object(helper,'command') as command:
                with patch('sys.argv',['helper','apply']), patch('sys.stdin',io.StringIO(json.dumps(request))):
                    helper.main()
                self.assertIn('192.168.2.200/24',target.read_text())
                self.assertTrue((helper.ROOT/'pending').exists())
                self.assertTrue(any('pos-lan-rollback' in str(call) for call in command.call_args_list))
                with patch('sys.argv',['helper','rollback']):
                    helper.main()
                self.assertEqual(original,target.read_text())
                self.assertFalse((helper.ROOT/'pending').exists())

    def test_invalid_request_preserves_config(self):
        with self.assertRaises(ValueError):
            helper.validate({'mode':'static','address':'not-an-ip'})

if __name__ == '__main__':
    unittest.main()
