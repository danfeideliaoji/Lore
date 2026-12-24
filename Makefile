.PHONY: fmt-check test race vet build check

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

check:
	powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1 check
