"""Architecture fitness check enforcing Python worker import boundaries."""

from pathlib import Path

from importlinter import cli


def test_worker_import_linter_contracts() -> None:
    worker_root = Path(__file__).resolve().parents[1]
    exit_code = cli.lint_imports(
        config_filename=str(worker_root / "pyproject.toml"),
        no_cache=True,
    )
    assert exit_code == 0, "import-linter detected broken architectural contracts"
