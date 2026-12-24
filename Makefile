.PHONY: fmt-check test race vet build proto proto-check check

fmt-check:
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1 fmt-check

test:
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1 test

race:
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1 race

vet:
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1 vet

build:
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1 build

proto:
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/proto.ps1 generate

proto-check:
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/proto.ps1 check

check:
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1 check
