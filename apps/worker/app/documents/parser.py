"""Hardened PDF and DOCX text extractor with magic-byte, zip-bomb, and timeout guards."""

from __future__ import annotations

import io
import os
import subprocess
import sys
import zipfile
from pathlib import Path
from typing import Literal

import docx
from pypdf import PdfReader

MAX_DOCUMENT_BYTES = 5 * 1024 * 1024  # 5 MiB
MAX_DOCX_ENTRIES = 200
MAX_DOCX_UNCOMPRESSED_BYTES = 25 * 1024 * 1024  # 25 MiB
MAX_DOCX_COMPRESSION_RATIO = 100
MAX_PDF_PAGES = 40
MAX_EXTRACTED_CHARS = 200_000
DEFAULT_PARSE_TIMEOUT_SECONDS = 10.0

PDF_MAGIC = b"%PDF-"
ZIP_MAGIC = b"PK\x03\x04"

DocumentKind = Literal["pdf", "docx"]


class DocumentParseError(Exception):
    """Base error for document parsing failures."""


class DocumentValidationError(DocumentParseError):
    """Raised when a document fails size, magic-byte, or zip-bomb validation."""


class DocumentSizeError(DocumentValidationError):
    """Raised when a document exceeds the 5 MiB limit or is empty."""


class DocumentParseTimeoutError(DocumentParseError):
    """Raised when document parsing exceeds the subprocess timeout."""


def detect_document_kind(data: bytes) -> DocumentKind:
    """Detect PDF or DOCX strictly from magic bytes and container structure."""
    if not data:
        raise DocumentSizeError("Document is empty")
    if len(data) > MAX_DOCUMENT_BYTES:
        raise DocumentSizeError(
            f"Document exceeds maximum allowed size of {MAX_DOCUMENT_BYTES} bytes"
        )

    if data.startswith(PDF_MAGIC):
        return "pdf"

    if data.startswith(ZIP_MAGIC):
        _validate_docx_zip(data)
        return "docx"

    raise DocumentValidationError("Unsupported document format")


def _validate_docx_zip(data: bytes) -> None:
    """Verify ZIP container is a valid DOCX and passes zip-bomb limits."""
    try:
        with zipfile.ZipFile(io.BytesIO(data), "r") as zf:
            infos = zf.infolist()
            if len(infos) > MAX_DOCX_ENTRIES:
                raise DocumentValidationError(
                    f"DOCX exceeds maximum entry count ({MAX_DOCX_ENTRIES})"
                )

            names = {info.filename for info in infos}
            has_content_types = "[Content_Types].xml" in names
            has_word_dir = any(name.startswith("word/") for name in names)
            if not (has_content_types and has_word_dir):
                raise DocumentValidationError("ZIP archive is not a valid DOCX document")

            total_uncompressed = 0
            total_compressed = 0
            for info in infos:
                if info.file_size < 0 or info.compress_size < 0:
                    raise DocumentValidationError("Invalid ZIP entry size")
                total_uncompressed += info.file_size
                total_compressed += info.compress_size

                if total_uncompressed > MAX_DOCX_UNCOMPRESSED_BYTES:
                    raise DocumentValidationError(
                        f"DOCX exceeds maximum uncompressed size ({MAX_DOCX_UNCOMPRESSED_BYTES} B)"
                    )

                if info.file_size > 0:
                    if info.compress_size == 0:
                        raise DocumentValidationError("DOCX entry has suspicious compression ratio")
                    if (info.file_size / info.compress_size) > MAX_DOCX_COMPRESSION_RATIO:
                        raise DocumentValidationError(
                            f"DOCX entry exceeds {MAX_DOCX_COMPRESSION_RATIO}:1 compression ratio"
                        )

            if total_uncompressed > 0 and (
                total_compressed == 0
                or (total_uncompressed / total_compressed) > MAX_DOCX_COMPRESSION_RATIO
            ):
                raise DocumentValidationError(
                    f"DOCX archive exceeds {MAX_DOCX_COMPRESSION_RATIO}:1 compression ratio"
                )
    except zipfile.BadZipFile as err:
        raise DocumentValidationError("Corrupted DOCX ZIP container") from err


def extract_text_in_process(data: bytes) -> str:
    """Validate and extract text from PDF or DOCX bytes in the current process."""
    kind = detect_document_kind(data)
    if kind == "pdf":
        return _extract_pdf_text(data)
    return _extract_docx_text(data)


def _extract_pdf_text(data: bytes) -> str:
    try:
        reader = PdfReader(io.BytesIO(data))
        if len(reader.pages) > MAX_PDF_PAGES:
            raise DocumentValidationError(f"PDF exceeds maximum page count ({MAX_PDF_PAGES})")
        pages: list[str] = []
        total_chars = 0
        for page in reader.pages:
            part = (page.extract_text() or "").strip()
            if part:
                total_chars += len(part)
                if total_chars > MAX_EXTRACTED_CHARS:
                    raise DocumentValidationError(
                        "PDF extracted text exceeds maximum allowed length"
                    )
                pages.append(part)
        return "\n".join(pages).strip()
    except DocumentValidationError:
        raise
    except Exception as err:
        raise DocumentValidationError(f"Failed to parse PDF: {err}") from err


def _paragraph_text_with_links(paragraph: docx.text.paragraph.Paragraph) -> str:
    """Extract paragraph text including DOCX <w:hyperlink> display text and target URLs."""
    w_ns = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
    r_ns = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
    parts: list[str] = []
    for child in paragraph._element:
        tag = child.tag.rsplit("}", 1)[-1]
        if tag == "r":
            for node in child.findall(f".//{{{w_ns}}}t"):
                if node.text:
                    parts.append(node.text)
        elif tag == "hyperlink":
            link_text = "".join(
                node.text for node in child.findall(f".//{{{w_ns}}}t") if node.text
            ).strip()
            rel_id = child.get(f"{{{r_ns}}}id")
            url = ""
            if rel_id and rel_id in paragraph.part.rels:
                url = str(paragraph.part.rels[rel_id].target_ref or "").strip()
            if link_text and url and url not in link_text:
                parts.append(f"{link_text} ({url})")
            elif link_text:
                parts.append(link_text)
            elif url:
                parts.append(url)
    return "".join(parts).strip()


def _extract_docx_text(data: bytes) -> str:
    try:
        document = docx.Document(io.BytesIO(data))
        parts: list[str] = []
        for paragraph in document.paragraphs:
            text = _paragraph_text_with_links(paragraph)
            if text:
                parts.append(text)
        for table in document.tables:
            for row in table.rows:
                cells = [
                    " ".join(
                        filter(None, (_paragraph_text_with_links(p) for p in cell.paragraphs))
                    ).strip()
                    for cell in row.cells
                ]
                cells = [c for c in cells if c]
                if cells:
                    parts.append(" | ".join(cells))
        combined = "\n".join(parts).strip()
        if len(combined) > MAX_EXTRACTED_CHARS:
            raise DocumentValidationError("DOCX extracted text exceeds maximum allowed length")
        return combined
    except DocumentValidationError:
        raise
    except Exception as err:
        raise DocumentValidationError(f"Failed to parse DOCX: {err}") from err


def _limit_subprocess_resources(timeout_seconds: float) -> None:
    """Apply POSIX CPU, file-write, and file-descriptor limits in parser child process."""
    try:
        import resource

        cpu_limit = max(2, int(timeout_seconds) + 2)
        resource.setrlimit(resource.RLIMIT_CPU, (cpu_limit, cpu_limit))
        resource.setrlimit(resource.RLIMIT_FSIZE, (0, 0))
        resource.setrlimit(resource.RLIMIT_NOFILE, (64, 64))
    except Exception:
        # Platform may not support all resource limits (e.g., non-POSIX).
        pass


def parse_document(
    data: bytes,
    timeout_seconds: float = DEFAULT_PARSE_TIMEOUT_SECONDS,
) -> str:
    """Parse PDF or DOCX bytes in an isolated subprocess with a hard timeout."""
    detect_document_kind(data)

    worker_root = str(Path(__file__).resolve().parents[2])
    env = {
        "PYTHONPATH": worker_root,
        "PATH": os.environ.get("PATH", "/usr/bin:/bin"),
        "LANG": "C.UTF-8",
    }

    preexec = (
        (lambda: _limit_subprocess_resources(timeout_seconds))
        if os.name == "posix"
        else None
    )
    proc = subprocess.Popen(
        [sys.executable, "-m", "app.documents.parser", "--worker"],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        env=env,
        preexec_fn=preexec,
    )
    try:
        stdout, stderr = proc.communicate(input=data, timeout=timeout_seconds)
    except subprocess.TimeoutExpired as err:
        proc.kill()
        proc.wait()
        raise DocumentParseTimeoutError(
            f"Document parsing timed out after {timeout_seconds}s"
        ) from err

    if proc.returncode == 2:
        msg = stderr.decode("utf-8", errors="replace").strip() or "Invalid document"
        raise DocumentValidationError(msg)
    if proc.returncode != 0:
        msg = stderr.decode("utf-8", errors="replace").strip() or "Document parse failed"
        raise DocumentParseError(msg)

    return stdout.decode("utf-8", errors="replace").strip()


def _worker_main() -> int:
    raw = sys.stdin.buffer.read()
    try:
        text = extract_text_in_process(raw)
    except DocumentValidationError as err:
        sys.stderr.write(str(err))
        return 2
    except Exception as err:
        sys.stderr.write(str(err))
        return 1
    sys.stdout.buffer.write(text.encode("utf-8"))
    return 0


if __name__ == "__main__" and "--worker" in sys.argv:
    raise SystemExit(_worker_main())
