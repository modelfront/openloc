# Acme QE

The quality estimation integration that **Your first integration** in the API
docs (`/api-docs/integrations/first-integration` on your OpenLoc) builds step
by step. Copy it, then swap in your vendor's API.

`make` builds `acme-qe-1.0.0.zip`. Upload it in OpenLoc under
**Integrations** → **New integration** → **Upload zip file**.

Here it builds against the OpenLoc source two folders up (`../..`). In a copy
next to your OpenLoc checkout, as the guide lays out, change `../..` to
`../openloc` in `go.mod` and the `Makefile`.
