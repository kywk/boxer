"""Run the management API tests against a disposable local database."""
import os
import subprocess
import secrets
import smoke as lab

with lab.environment():
    os.environ['POSTGRES_PASSWORD'] = secrets.token_hex(24)
    lab.start('store', lab.PG, '-e', 'POSTGRES_PASSWORD', '-p', '127.0.0.1::5432')
    lab.wait(lambda: subprocess.call(['docker', 'exec', lab.containers['store'],
             'pg_isready', '-q', '-h', '127.0.0.1', '-U', 'postgres']) == 0, 'postgres')
    port = lab.ports['store', 5432]
    os.environ['BOXER_TEST_DATABASE_URL'] = (
        f"postgres://postgres:{os.environ['POSTGRES_PASSWORD']}@127.0.0.1:{port}/postgres?sslmode=disable")
    subprocess.run(['go', 'test', '-count=1', '-timeout=75s', './...'],
                   cwd=lab.HERE.parent / 'server', check=True)
