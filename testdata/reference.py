"""Check synthetic examples against an available legacy implementation.

Set PYTHONPATH to the reference modules; no native preferences are accessed.
"""
import io
import json
from pathlib import Path
import shutil
import tempfile

import msm
import msm_store


class MissingBackend:
    def read(self, scope, domain, key, **kwargs):
        return msm.MISSING

    def write(self, *args):
        raise AssertionError('The selected cases must not write')


class Terminal(io.StringIO):
    def isatty(self):
        return True


def main():
    fixture = Path(__file__).resolve().parent
    expected = json.loads((fixture / 'expected.json').read_text())
    with tempfile.TemporaryDirectory() as tmp:
        directory = Path(tmp) / 'snapshot'
        shutil.copytree(fixture, directory)
        directory.chmod(0o700)
        for path in directory.iterdir():
            path.chmod(0o600)
        document = msm_store.load_directory(directory)
        assert len(document['entries']) == 7
        cases = {}
        for name, answers in [('dry_missing', None), ('recover_skip', 's\n' * 7),
                              ('recover_quit', 'q\n'), ('recover_eof', '')]:
            output = io.StringIO()
            if answers is None:
                status = msm.preview(document, MissingBackend(), output, all_preferences=True)
            else:
                status = msm.recover(document, MissingBackend(), Terminal(answers), output,
                                     all_preferences=True)
            cases[name] = {'status': status, 'stdout': output.getvalue()}
        if cases != expected:
            raise AssertionError('Reference results differ from expected.json')
    print('Legacy directory and four synthetic cases match expected.json')


if __name__ == '__main__':
    main()
