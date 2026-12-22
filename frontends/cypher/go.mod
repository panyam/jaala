module github.com/panyam/jaala/frontends/cypher

go 1.27.4

toolchain go1.27.5

require (
	github.com/panyam/jaala v0.1.120
	github.com/panyam/jaala/frontends/nl v0.1.120
)

replace github.com/panyam/jaala => ../../

replace github.com/panyam/jaala/frontends/nl => ../../frontends/nl
