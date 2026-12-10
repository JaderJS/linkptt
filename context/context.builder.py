
#!/usr/bin/env python3

from __future__ import annotations

import argparse
import ast
import io
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import tokenize

from dataclasses import dataclass
from pathlib import Path
from typing import Callable


# ============================================================
# CONFIGURATION
# ============================================================

MAX_FILE_SIZE = 1024 * 1024
MAX_TOTAL_SIZE = 50 * 1024 * 1024

EXCLUDED_DIRS = {
    ".git", ".hg", ".svn",
    "node_modules", "vendor",
    ".cache", ".turbo", ".next",
    ".output", ".tanstack",
    "dist", "build", "coverage",
    "tmp", "temp", "data", "debug",
    "artifacts", ".idea", ".vscode",
    "__pycache__", ".venv", "venv",
    "target", ".pytest_cache", "context",".data",
    # "apps",
    # "packages"
    # "cmd","bin","contracts","docs","internal","migrations","pkg","tmp"
}

EXCLUDED_PATTERNS = (
    "*.gitkeep",
    ".gitignore",
    "*.lock",
    "*.min.js",
    "*.min.css",
    "*.map",
    "*.log",
    "*.tsbuildinfo",
    "*.pb.go",
    "*.generated.go",
    "*.pem",
    "*.key",
    "*.crt",
    "*.p12",
    "*.pfx",
    "*.sqlite",
    "*.db",
    "*.dump",
    "*.zip",
    "*.tar",
    "*.gz",
    "*.7z",
    "*.rar",
    "*.exe",
    "*.so",
    "*.dll",
    "*.dylib",
    "*.wasm",
    "*.bin",
)

INCLUDED_EXTENSIONS = {
    ".go", ".mod", ".work",
    ".ts", ".tsx", ".js", ".jsx",
    ".mjs", ".cjs", ".mts", ".cts",
    ".json", ".jsonc",
    ".yaml", ".yml", ".toml",
    ".sql", ".sh", ".bash",
    ".css", ".scss", ".html",
    ".proto", ".graphql", ".gql",
    ".prisma", ".xml", ".svg",
    ".cfg", ".conf", ".ini",
    ".py", ".rs", ".c", ".h",
    ".cpp", ".hpp", ".java", ".kt",
}

INCLUDED_NAMES = {
    "Dockerfile", "Containerfile",
    "Makefile", "Justfile", "Taskfile",
    "go.work", "go.mod",
    "package.json", "tsconfig.json",
    "biome.json", "biome.jsonc",
    ".gitignore", ".dockerignore",
    ".npmrc", ".editorconfig",
    ".env.example", ".env.sample",
    ".env.template",
    ".golangci.yml", ".golangci.yaml",
    "air.toml", "Procfile",
    "README", "LICENSE",
}

SENSITIVE_NAMES = {
    "credentials.json",
    "secrets.json",
    "service-account.json",
}

# ============================================================
# DATA TYPES
# ============================================================

@dataclass
class ProcessingResult:
    content: str
    processed: bool
    processor: str


@dataclass
class Statistics:
    included: int = 0
    skipped: int = 0
    original_bytes: int = 0
    output_bytes: int = 0
    original_lines: int = 0
    output_lines: int = 0
    processed: int = 0
    preserved: int = 0


Processor = Callable[[Path, str], ProcessingResult]


# ============================================================
# HELPERS
# ============================================================

def matches_pattern(filename: str) -> bool:
    from fnmatch import fnmatch

    return any(
        fnmatch(filename, pattern)
        for pattern in EXCLUDED_PATTERNS
    )


def is_sensitive(path: Path) -> bool:
    name = path.name

    if name in SENSITIVE_NAMES:
        return True

    if name == ".env" or name.startswith(".env."):
        return name not in {
            ".env.example",
            ".env.sample",
            ".env.template",
        }

    if name.startswith((
        "id_rsa",
        "id_ed25519",
        "id_ecdsa",
    )):
        return True

    return False


def is_binary(content: bytes) -> bool:
    return b"\x00" in content


def is_included(path: Path) -> bool:
    return (
        path.suffix.lower() in INCLUDED_EXTENSIONS
        or path.name in INCLUDED_NAMES
    )


def read_text(path: Path) -> tuple[str, bytes]:
    raw = path.read_bytes()

    if is_binary(raw):
        raise ValueError("Binary file")

    return raw.decode("utf-8-sig"), raw


def count_lines(content: str) -> int:
    return len(content.splitlines())


# ============================================================
# ESBUILD
# ============================================================

def find_esbuild(root: Path) -> str | None:
    local = root / "node_modules" / ".bin" / "esbuild"

    if local.is_file() and os.access(local, os.X_OK):
        return str(local)

    return shutil.which("esbuild")


def process_esbuild(
    path: Path,
    content: str,
    executable: str,
) -> ProcessingResult:

    extension = path.suffix.lower()

    loader = {
        ".ts": "ts",
        ".tsx": "tsx",
        ".js": "js",
        ".jsx": "jsx",
        ".mjs": "js",
        ".cjs": "js",
        ".mts": "ts",
        ".cts": "ts",
        ".css": "css",
        ".scss": "css",
    }.get(extension)

    if loader is None:
        raise ValueError("Unsupported esbuild extension")

    command = [
        executable,
        "--loader=" + loader,
        "--minify-whitespace",
        "--minify-syntax",
        "--legal-comments=none",
        "--charset=utf8",
    ]

    result = subprocess.run(
        command,
        input=content,
        capture_output=True,
        text=True,
        encoding="utf-8",
        timeout=30,
        check=False,
    )

    if result.returncode != 0:
        raise RuntimeError(result.stderr.strip())

    return ProcessingResult(
        content=result.stdout,
        processed=True,
        processor="esbuild",
    )


# ============================================================
# GO AST PROCESSOR
# ============================================================

GO_HELPER = r'''
package main

import (
    "go/scanner"
    "go/token"
    "os"
    "strings"
)

func main() {
    source, err := os.ReadFile("/dev/stdin")
    if err != nil {
        panic(err)
    }

    fset := token.NewFileSet()
    file := fset.AddFile("", -1, len(source))

    var s scanner.Scanner
    s.Init(file, source, nil, 0)

    var output strings.Builder

    first := true

    for {
        _, tok, lit := s.Scan()

        if tok == token.EOF {
            break
        }

        if tok == token.SEMICOLON {
            lit = ";"
        } else if lit == "" {
            lit = tok.String()
        }

        if !first {
            output.WriteByte(' ')
        }

        output.WriteString(lit)
        first = false
    }

    os.Stdout.WriteString(output.String())
}
'''

class GoProcessor:

    def __init__(self):
        self.binary: str | None = None
        self.temp_dir: tempfile.TemporaryDirectory | None = None

    def initialize(self) -> None:
        if not shutil.which("go"):
            return

        self.temp_dir = tempfile.TemporaryDirectory(
            prefix="context-builder-"
        )

        source = Path(self.temp_dir.name) / "main.go"
        binary = Path(self.temp_dir.name) / "go-strip-comments"

        source.write_text(GO_HELPER, encoding="utf-8")

        result = subprocess.run(
            [
                "go",
                "build",
                "-o",
                str(binary),
                str(source),
            ],
            capture_output=True,
            text=True,
            timeout=60,
            check=False,
        )

        if result.returncode == 0:
            self.binary = str(binary)

    def process(
        self,
        path: Path,
        content: str,
    ) -> ProcessingResult:

        if not self.binary:
            raise RuntimeError("Go AST processor unavailable")

        result = subprocess.run(
            [self.binary],
            input=content,
            capture_output=True,
            text=True,
            encoding="utf-8",
            timeout=30,
            check=False,
        )

        if result.returncode != 0:
            raise RuntimeError(result.stderr.strip())

        return ProcessingResult(
            content=result.stdout,
            processed=True,
            processor="go-ast",
        )

    def close(self) -> None:
        if self.temp_dir:
            self.temp_dir.cleanup()


# ============================================================
# PYTHON PROCESSOR
# ============================================================

def process_python(
    path: Path,
    content: str,
) -> ProcessingResult:

    tokens = []

    for token_info in tokenize.generate_tokens(
        io.StringIO(content).readline
    ):
        if token_info.type == tokenize.COMMENT:
            continue

        tokens.append(token_info)

    compact = tokenize.untokenize(tokens)

    # Valida que o resultado continue sendo Python válido.
    ast.parse(compact)

    return ProcessingResult(
        content=compact,
        processed=True,
        processor="python-tokenize",
    )


# ============================================================
# JSON PROCESSOR
# ============================================================

def process_json(
    path: Path,
    content: str,
) -> ProcessingResult:

    data = json.loads(content)

    compact = json.dumps(
        data,
        ensure_ascii=False,
        separators=(",", ":"),
    )

    return ProcessingResult(
        content=compact,
        processed=True,
        processor="json",
    )


# ============================================================
# PROCESSOR DISPATCHER
# ============================================================

class ProcessorRegistry:

    def __init__(self, root: Path):
        self.esbuild = find_esbuild(root)
        self.go = GoProcessor()
        self.go.initialize()

    def process(
        self,
        path: Path,
        content: str,
    ) -> ProcessingResult:

        extension = path.suffix.lower()

        try:
            if extension in {
                ".ts", ".tsx", ".js", ".jsx",
                ".mjs", ".cjs", ".mts", ".cts",
                ".css", ".scss",
            }:
                if not self.esbuild:
                    raise RuntimeError("esbuild not installed")

                return process_esbuild(
                    path,
                    content,
                    self.esbuild,
                )

            if extension == ".go":
                return self.go.process(path, content)

            if extension == ".py":
                return process_python(path, content)

            if extension == ".json":
                return process_json(path, content)

        except Exception as error:
            print(
                f"[WARN] {path}: {error}",
                file=sys.stderr,
            )

        # Fail-safe: preserva o conteúdo original.
        return ProcessingResult(
            content=content,
            processed=False,
            processor="original",
        )

    def close(self) -> None:
        self.go.close()


# ============================================================
# FILE DISCOVERY
# ============================================================

def discover_files(root: Path, output: Path) -> list[Path]:

    files = []

    output_resolved = output.resolve()

    for current, directories, filenames in os.walk(
        root,
        followlinks=False,
    ):

        directories[:] = sorted(
            directory
            for directory in directories
            if directory not in EXCLUDED_DIRS
            and not (Path(current) / directory).is_symlink()
        )

        for filename in sorted(filenames):
            path = Path(current) / filename

            if path.is_symlink():
                continue

            if path.resolve() == output_resolved:
                continue

            if not is_included(path):
                continue

            if is_sensitive(path):
                continue

            if matches_pattern(filename):
                continue

            files.append(path)

    return sorted(files)


# ============================================================
# PROJECT TREE
# ============================================================

def generate_tree(root: Path) -> str:

    lines = [f"PROJECT: {root.name}", ""]

    def walk(directory: Path, prefix: str = "") -> None:

        entries = sorted(
            (
                item
                for item in directory.iterdir()
                if item.name not in EXCLUDED_DIRS
                and not item.is_symlink()
            ),
            key=lambda item: (
                not item.is_dir(),
                item.name.lower(),
            ),
        )

        for index, item in enumerate(entries):
            last = index == len(entries) - 1

            connector = "└── " if last else "├── "

            lines.append(prefix + connector + item.name)

            if item.is_dir():
                next_prefix = prefix + (
                    "    " if last else "│   "
                )
                walk(item, next_prefix)

    walk(root)

    return "\n".join(lines)


# ============================================================
# CONTEXT GENERATOR
# ============================================================

def generate_context(
    root: Path,
    output: Path,
    max_total_size: int,
) -> Statistics:

    stats = Statistics()

    files = discover_files(root, output)

    registry = ProcessorRegistry(root)

    try:
        output.parent.mkdir(
            parents=True,
            exist_ok=True,
        )

        with output.open(
            "w",
            encoding="utf-8",
            newline="\n",
        ) as destination:

            destination.write(
                "# PROJECT CONTEXT\n\n"
            )

            destination.write(
                f"Root: {root}\n"
            )

            destination.write(
                f"Files discovered: {len(files)}\n\n"
            )

            destination.write(
                "# PROJECT STRUCTURE\n\n"
            )

            destination.write(
                generate_tree(root)
            )

            destination.write(
                "\n\n# SOURCE FILES\n"
            )

            for path in files:

                try:
                    content, raw = read_text(path)

                    original_size = len(raw)

                    if original_size > MAX_FILE_SIZE:
                        stats.skipped += 1
                        continue

                    if (
                        max_total_size > 0
                        and stats.original_bytes + original_size
                        > max_total_size
                    ):
                        print(
                            "[WARN] Global size limit reached",
                            file=sys.stderr,
                        )
                        break

                    result = registry.process(
                        path,
                        content,
                    )

                    relative_path = path.relative_to(root)

                    header = (
                        "\n\n"
                        + "=" * 72
                        + "\n"
                        + f"FILE: {relative_path}\n"
                        + f"PROCESSOR: {result.processor}\n"
                        + "=" * 72
                        + "\n\n"
                    )

                    destination.write(header)
                    destination.write(result.content)
                    destination.write("\n")

                    stats.included += 1
                    stats.original_bytes += original_size
                    stats.original_lines += count_lines(content)

                    stats.output_lines += count_lines(
                        result.content
                    )

                    if result.processed:
                        stats.processed += 1
                    else:
                        stats.preserved += 1

                except Exception as error:
                    stats.skipped += 1

                    print(
                        f"[WARN] Skipping {path}: {error}",
                        file=sys.stderr,
                    )

        stats.output_bytes = output.stat().st_size

    finally:
        registry.close()

    return stats


# ============================================================
# CLI
# ============================================================

def main() -> int:

    parser = argparse.ArgumentParser(
        description="Semantic project context builder"
    )

    parser.add_argument(
        "output",
        nargs="?",
        default="context.txt",
    )

    parser.add_argument(
        "root",
        nargs="?",
        default=".",
    )

    parser.add_argument(
        "--max-total-size",
        type=int,
        default=MAX_TOTAL_SIZE,
        help="Maximum original input bytes. Use 0 for unlimited.",
    )

    args = parser.parse_args()

    root = Path(args.root).resolve()
    output = Path(args.output).resolve()

    if not root.is_dir():
        parser.error(f"Invalid project directory: {root}")

    if output == root or root in output.parents:
        # A generated file inside the project is allowed.
        pass

    print("[INFO] Discovering project files...")

    stats = generate_context(
        root=root,
        output=output,
        max_total_size=args.max_total_size,
    )

    print("\n========== CONTEXT BUILDER ==========")
    print(f"Output:          {output}")
    print(f"Included:        {stats.included}")
    print(f"Skipped:         {stats.skipped}")
    print(f"Processed:       {stats.processed}")
    print(f"Preserved:       {stats.preserved}")
    print(f"Original size:   {stats.original_bytes:,} bytes")
    print(f"Output size:     {stats.output_bytes:,} bytes")
    print(f"Original lines:  {stats.original_lines:,}")
    print(f"Output lines:    {stats.output_lines:,}")

    if stats.original_bytes:
        reduction = (
            1 - stats.output_bytes / stats.original_bytes
        ) * 100

        print(f"Reduction:       {reduction:.2f}%")

    print("=====================================")

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
