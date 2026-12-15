# Annual industry regression fixtures

Source commit [f06fd530](https://github.com/afrimadonidinata/balaka/tree/f06fd53032ec0b2cbab43089ee973b5fbba15d14/src/test/resources).
The CSV files run only in the isolated PostgreSQL test database. Use
`BROWSER_TESTS=1 bash scripts/test-postgres.sh` with the README prerequisites.

- Each directory includes the Java demo-data transactions and pre-closing
  expected balances. The staff fixture keeps only employee ID, PTKP status
  and hire date from 15_employees.csv. Salaries and JKK classes come from
  the four Demo*DataLoader classes. Only the project codes are needed
  for journal attribution. The test generates no customer contact data.
- The inventory files come from testdata/coffee and testdata/seller.
  Coffee manufacturing uses the two historical January 2024 orders already
  in the seed. The additional December 2025 croissant order costs the six
  components at current stock values. Historical PROD-001 records IDR
  106,920 of output while its component movements sum to IDR 207,300.
  Both historical values are preserved. The new batch costs IDR 207,300.
- The Go loader posts transactions using the application journal, payroll,
  depreciation and inventory routines. It checks monthly balances, every
  nonzero account at December 31 (IDR 1 tolerance as in Java), and retained
  earnings after closing. Chromium checks reports, payroll and inventory
  before closing. The UI checks cover representative results rather than
  every Java form interaction, screenshot or tax attachment.

| Pack | Source actions | Expected accounts | Staff |
| --- | ---: | ---: | ---: |
| Campus | 126 | 25 | 8 |
| Coffee shop | 126 | 23 | 6 |
| IT services | 80 | 18 | 5 |
| Online seller | 162 | 24 | 4 |
