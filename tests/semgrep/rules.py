import os
import subprocess

import httpx


def bad_examples(cmd: str) -> None:
    # ruleid: intraview-no-shell-subprocess-python
    subprocess.Popen(cmd, shell=True)
    # ruleid: intraview-no-shell-subprocess-python
    os.system(cmd)
    # ruleid: intraview-no-insecure-tls-python
    _ = httpx.AsyncClient(verify=False)
    # ruleid: intraview-no-direct-llm-outside-adapter-python
    _ = "https://api.groq.com/openai/v1"


def good_examples(args: list[str]) -> None:
    # ok: intraview-no-shell-subprocess-python
    subprocess.Popen(args)
    # ok: intraview-no-insecure-tls-python
    _ = httpx.AsyncClient(timeout=10.0)
