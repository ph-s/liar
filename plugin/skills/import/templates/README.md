# Payments API mock

A mock of the Payments API, served by [liar](https://github.com/ph-s/liar). It stands in for the
real API and answers as version 2.3.0 of the API's OpenAPI spec describes.

## The spec

- File: [`spec/payments.yaml`](spec/payments.yaml)
- Version: 2.3.0
- Source: <https://payments.example.com/openapi.yaml>
- Served at: `/openapi.yaml`, where the real API serves it

## Run it

With liar on your `PATH`, in this folder:

```sh
liar serve --port 8080
```

To see which version of the spec a running mock stands in for:

```sh
curl -s http://127.0.0.1:8080/openapi.yaml | grep -m 1 'version:'
```

## Changelog

### 2.3.0

- Imported from version 2.3.0 of the spec.
