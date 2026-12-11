"""Tests for hardened PDF/DOCX document parsing, zip-bomb guards, and timeout kill."""

import io
import subprocess
import sys
import zipfile

import docx
import pytest
from fastapi.testclient import TestClient
from pypdf import PdfWriter

from app.config import Settings
from app.documents.parser import (
    MAX_DOCUMENT_BYTES,
    MAX_DOCX_ENTRIES,
    DocumentParseTimeoutError,
    DocumentSizeError,
    DocumentValidationError,
    detect_document_kind,
    parse_document,
)
from app.main import create_app
from app.security.hmac_auth import sign_request

TEST_SECRET = "test-hmac-secret-0123456789abcdef"


def _make_docx(text: str = "Staff Software Engineer") -> bytes:
    doc = docx.Document()
    doc.add_paragraph(text)
    buf = io.BytesIO()
    doc.save(buf)
    return buf.getvalue()


def _make_blank_pdf() -> bytes:
    writer = PdfWriter()
    writer.add_blank_page(width=200, height=200)
    buf = io.BytesIO()
    writer.write(buf)
    return buf.getvalue()


def _make_zip_with_entries(
    entries: list[tuple[str, bytes]], compress: int = zipfile.ZIP_DEFLATED
) -> bytes:
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", compression=compress) as zf:
        for name, content in entries:
            zf.writestr(name, content)
    return buf.getvalue()


def test_parse_valid_docx_and_pdf() -> None:
    docx_bytes = _make_docx("Built high-throughput Go and Python services.")
    assert detect_document_kind(docx_bytes) == "docx"
    extracted = parse_document(docx_bytes)
    assert "Built high-throughput Go and Python services." in extracted

    pdf_bytes = _make_blank_pdf()
    assert detect_document_kind(pdf_bytes) == "pdf"
    assert parse_document(pdf_bytes) == ""


def test_magic_byte_spoofing_rejected() -> None:
    with pytest.raises(DocumentValidationError):
        parse_document(b"Not a real PDF even if uploaded as resume.pdf")

    with pytest.raises(DocumentValidationError):
        parse_document(b"\x89PNG\r\n\x1a\nfake-png-content")

    plain_zip = _make_zip_with_entries([("readme.txt", b"not a docx")])
    with pytest.raises(DocumentValidationError):
        parse_document(plain_zip)


def test_empty_and_oversized_documents_rejected() -> None:
    with pytest.raises(DocumentSizeError):
        parse_document(b"")

    oversized = b"%PDF-" + (b"0" * MAX_DOCUMENT_BYTES)
    with pytest.raises(DocumentSizeError):
        parse_document(oversized)

    app = create_app(Settings(internal_hmac_secret=TEST_SECRET))
    client = TestClient(app)
    headers = sign_request(TEST_SECRET, "POST", "/internal/parse", oversized)
    resp = client.post("/internal/parse", content=oversized, headers=headers)
    assert resp.status_code == 413


def test_docx_zip_bomb_entry_count_limit() -> None:
    entries = [("[Content_Types].xml", b"<Types/>"), ("word/document.xml", b"<w:document/>")]
    entries.extend((f"word/extra_{i}.xml", b"x") for i in range(MAX_DOCX_ENTRIES))
    bomb = _make_zip_with_entries(entries)

    with pytest.raises(DocumentValidationError, match="entry count"):
        parse_document(bomb)


def test_docx_zip_bomb_compression_ratio_and_uncompressed_limit() -> None:
    # 500 KB of zeros compresses to < 1 KB, triggering the >100:1 compression ratio guard.
    high_ratio_docx = _make_zip_with_entries(
        [
            ("[Content_Types].xml", b"<Types/>"),
            ("word/document.xml", b"0" * (512 * 1024)),
        ],
        compress=zipfile.ZIP_DEFLATED,
    )
    with pytest.raises(DocumentValidationError, match="compression ratio"):
        parse_document(high_ratio_docx)

    # 26 entries of 1 MiB incompressible-ish? Wait: random/varied bytes exceed 5MB compressed,
    # so test >25MB uncompressed with multiple deflated entries of repeated text.
    big_uncompressed = _make_zip_with_entries(
        [("[Content_Types].xml", b"<Types/>")]
        + [(f"word/part_{i}.xml", b"A" * (1024 * 1024)) for i in range(26)],
        compress=zipfile.ZIP_DEFLATED,
    )
    with pytest.raises(DocumentValidationError):
        parse_document(big_uncompressed)


def test_subprocess_timeout_kills_child_process(monkeypatch: pytest.MonkeyPatch) -> None:
    spawned: list[subprocess.Popen[bytes]] = []
    real_popen = subprocess.Popen

    def slow_popen(*args: object, **kwargs: object) -> subprocess.Popen[bytes]:
        proc = real_popen(
            [sys.executable, "-c", "import sys, time; sys.stdin.buffer.read(); time.sleep(10)"],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )
        spawned.append(proc)
        return proc

    monkeypatch.setattr("app.documents.parser.subprocess.Popen", slow_popen)

    with pytest.raises(DocumentParseTimeoutError):
        parse_document(_make_docx("hello"), timeout_seconds=0.1)

    assert len(spawned) == 1
    assert spawned[0].poll() is not None


def test_docx_preserves_hyperlink_urls() -> None:
    from docx.oxml import OxmlElement
    from docx.oxml.ns import qn

    doc = docx.Document()
    p = doc.add_paragraph("Links: ")
    rel_id = p.part.relate_to(
        "https://github.com/lightning4747",
        docx.opc.constants.RELATIONSHIP_TYPE.HYPERLINK,
        is_external=True,
    )
    hyperlink = OxmlElement("w:hyperlink")
    hyperlink.set(qn("r:id"), rel_id)
    run = OxmlElement("w:r")
    text_el = OxmlElement("w:t")
    text_el.text = "GitHub"
    run.append(text_el)
    hyperlink.append(run)
    p._p.append(hyperlink)

    buf = io.BytesIO()
    doc.save(buf)

    extracted = parse_document(buf.getvalue())
    assert "GitHub (https://github.com/lightning4747)" in extracted
