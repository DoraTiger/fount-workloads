# A synthetic market for document indexing and field extraction

[简体中文](document-market_zh.md)

The [document service catalogue](document-market.yaml) uses `requires` to name each service’s immediate dependency. For example, `document_index` and `field_completeness` both require `field_extract`. The `providers` field sets the supplier count, and `contract` identifies capabilities with a common output format.

## Business tasks

| Business task | How services use the output | Sources |
|---|---|---|
| Indexing and field verification | Indexing a digital invoice, checking its required fields and registering it all consume extracted fields. Scanned invoices use OCR. Fillable PDFs can supply named fields directly. In this recipe, the three extractor types have partially overlapping supplier sets. All return the same set of normalized invoice fields. | OpenSearch uses Tika to extract attachment content. DocILE defines business-document field extraction. PDFBox exposes form fields. [OpenSearch](https://docs.opensearch.org/latest/install-and-configure/additional-plugins/ingest-attachment-plugin/) · [DocILE](https://docile.rossum.ai/) · [PDFBox forms](https://pdfbox.apache.org/docs/2.0.13/javadocs/org/apache/pdfbox/pdmodel/interactive/form/PDAcroForm.html) |
| Line-item export and table search | Amount checks and line-item exports consume invoice rows. Purchase-order and invoice parsers return the same fields for item, quantity and unit price. They both use table cells, which can also feed a table index. | DocILE includes line-item recognition. PubTables-1M distinguishes table detection and structure recognition with annotations for rows, columns and cells. [DocILE](https://docile.rossum.ai/) · [PubTables-1M](https://github.com/microsoft/table-transformer) |
| Scholarly document retrieval | Citation indexing and bibliography export share a reference parser. Reference-list and header parsing share positioned text. A separate catalogue can read embedded title and author metadata. | GROBID documents cascaded processing and offers separate header and reference APIs. PDFBox exposes document metadata. [GROBID architecture](https://grobid.readthedocs.io/en/latest/Principles/) · [GROBID API](https://grobid.readthedocs.io/en/latest/Grobid-service/) · [PDF metadata](https://pdfbox.apache.org/docs/2.0.13/javadocs/org/apache/pdfbox/pdmodel/PDDocumentInformation.html) |

There are 18 top-level entries and 33 capabilities that can be requested directly. Eleven components each have at least two immediate consumers. The deepest chain takes four dependency edges from invoice line export through row parsing, cell extraction and table detection to a page image. Each service in this catalogue has at most one direct dependency.

## Independent controls

- Each caller draws one to three interests. Digital indexing has an inclusion weight of 4, field completeness and scanned indexing each have a weight of 2, and other entry points have a weight of 1. Once a caller has its interests, it sends each request to the active entry point (65%), one of its components (25%) or its standalone leaf (10%).
- `quality.mean_bp` and `quality.scale_bp` set the mean and scale in basis points. `loading` controls the weight of the shared provider factor. In an expanded recipe, `quality_bp` on a `publish` event sets the quality of an individual version.
- `versions.mean_interval_seconds` sets the mean interval between releases for each provider and capability. `declared_share` gives the probability that a new version names its predecessor.

## Generate node inputs

Run these commands from the repository root.

```sh
python generate_workload.py examples/open-market/document-market.yaml output/documents/world
python generate_transaction.py output/documents/world
```

`tps` counts root requests per node per second. Use `--set` to override a field, for example `--set seconds=10`. Changing `nodes` scales the edge count and the supplier count for each capability. See [document-market parameters](../../docs/configuration.md#document-market-parameters).
