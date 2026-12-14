CREATE TABLE public.flyway_schema_history (
    installed_rank integer NOT NULL,
    version character varying(50),
    description character varying(200) NOT NULL,
    type character varying(20) NOT NULL,
    script character varying(1000) NOT NULL,
    checksum integer,
    installed_by character varying(100) NOT NULL,
    installed_on timestamp without time zone DEFAULT now() NOT NULL,
    execution_time integer NOT NULL,
    success boolean NOT NULL
);
INSERT INTO public.flyway_schema_history VALUES (1, '001', 'security', 'SQL', 'V001__security.sql', 998030233, 'postgres', '2026-12-14 06:18:45.280979', 41, true);
INSERT INTO public.flyway_schema_history VALUES (2, '002', 'core schema', 'SQL', 'V002__core_schema.sql', 584709293, 'postgres', '2026-12-14 06:18:45.412192', 621, true);
INSERT INTO public.flyway_schema_history VALUES (3, '003', 'feature schema', 'SQL', 'V003__feature_schema.sql', 2087956521, 'postgres', '2026-12-14 06:18:46.13539', 272, true);
INSERT INTO public.flyway_schema_history VALUES (4, '004', 'seed data', 'SQL', 'V004__seed_data.sql', -1590895538, 'postgres', '2026-12-14 06:18:46.448123', 21, true);
INSERT INTO public.flyway_schema_history VALUES (5, '005', 'tax filing register', 'SQL', 'V005__tax_filing_register.sql', 329152514, 'postgres', '2026-12-14 06:18:46.489401', 49, true);
INSERT INTO public.flyway_schema_history VALUES (6, '006', 'api scope hardening', 'SQL', 'V006__api_scope_hardening.sql', 1072112862, 'postgres', '2026-12-14 06:18:46.566923', 32, true);
INSERT INTO public.flyway_schema_history VALUES (7, '007', 'journal entry line order', 'SQL', 'V007__journal_entry_line_order.sql', 45746424, 'postgres', '2026-12-14 06:18:46.61685', 18, true);
INSERT INTO public.flyway_schema_history VALUES (8, '008', 'fiscal treatment benefit in kind', 'SQL', 'V008__fiscal_treatment_benefit_in_kind.sql', 2081892489, 'postgres', '2026-12-14 06:18:46.659932', 77, true);
INSERT INTO public.flyway_schema_history VALUES (9, '009', 'withholding payments', 'SQL', 'V009__withholding_payments.sql', 2086009341, 'postgres', '2026-12-14 06:18:46.759904', 41, true);
INSERT INTO public.flyway_schema_history VALUES (10, '010', 'sales tax chain', 'SQL', 'V010__sales_tax_chain.sql', 296437370, 'postgres', '2026-12-14 06:18:46.838326', 8, true);
INSERT INTO public.flyway_schema_history VALUES (11, '011', 'payroll bonus thr reconciliation', 'SQL', 'V011__payroll_bonus_thr_reconciliation.sql', 57814621, 'postgres', '2026-12-14 06:18:46.8544', 17, true);
INSERT INTO public.flyway_schema_history VALUES (12, '012', 'fixed asset register', 'SQL', 'V012__fixed_asset_register.sql', 1562314229, 'postgres', '2026-12-14 06:18:46.889449', 48, true);
INSERT INTO public.flyway_schema_history VALUES (13, '013', 'evidence completeness', 'SQL', 'V013__evidence_completeness.sql', 1094712984, 'postgres', '2026-12-14 06:18:46.999959', 26, true);
INSERT INTO public.flyway_schema_history VALUES (14, '014', 'period close checks', 'SQL', 'V014__period_close_checks.sql', 1434642962, 'postgres', '2026-12-14 06:18:47.032452', 4, true);
INSERT INTO public.flyway_schema_history VALUES (15, '015', 'tax self test', 'SQL', 'V015__tax_self_test.sql', -818649769, 'postgres', '2026-12-14 06:18:47.043598', 7, true);
INSERT INTO public.flyway_schema_history VALUES (16, '016', 'tax audit workspace', 'SQL', 'V016__tax_audit_workspace.sql', 1964323729, 'postgres', '2026-12-14 06:18:47.056124', 43, true);
INSERT INTO public.flyway_schema_history VALUES (17, '017', 'tax object codes coretax', 'SQL', 'V017__tax_object_codes_coretax.sql', -1386926994, 'postgres', '2026-12-14 06:18:47.107606', 6, true);
INSERT INTO public.flyway_schema_history VALUES (18, '018', 'widen encrypted bank account number', 'SQL', 'V018__widen_encrypted_bank_account_number.sql', 387524831, 'postgres', '2026-12-14 06:18:47.12037', 2, true);
INSERT INTO public.flyway_schema_history VALUES (19, '021', 'mfa totp', 'SQL', 'V021__mfa_totp.sql', -1183134889, 'postgres', '2026-12-14 06:18:47.127979', 6, true);
INSERT INTO public.flyway_schema_history VALUES (20, '022', 'user credentials', 'SQL', 'V022__user_credentials.sql', 891836750, 'postgres', '2026-12-14 06:18:47.138461', 8, true);
INSERT INTO public.flyway_schema_history VALUES (21, '023', 'cash bank flag', 'SQL', 'V023__cash_bank_flag.sql', 869137573, 'postgres', '2026-12-14 06:18:47.15176', 7, true);
INSERT INTO public.flyway_schema_history VALUES (22, '024', 'alert event open per rule', 'SQL', 'V024__alert_event_open_per_rule.sql', 1173286296, 'postgres', '2026-12-14 06:18:47.164717', 5, true);
INSERT INTO public.flyway_schema_history VALUES (23, '025', 'fiscal adjustment links', 'SQL', 'V025__fiscal_adjustment_links.sql', -1202250009, 'postgres', '2026-12-14 06:18:47.176387', 14, true);
INSERT INTO public.flyway_schema_history VALUES (24, '026', 'payroll payments', 'SQL', 'V026__payroll_payments.sql', 1052517491, 'postgres', '2026-12-14 06:18:47.196974', 22, true);
INSERT INTO public.flyway_schema_history VALUES (25, '027', 'monthly tax check', 'SQL', 'V027__monthly_tax_check.sql', 439793361, 'postgres', '2026-12-14 06:18:47.225353', 21, true);
INSERT INTO public.flyway_schema_history VALUES (26, '028', 'prepaid rent role', 'SQL', 'V028__prepaid_rent_role.sql', 770974966, 'postgres', '2026-12-14 06:18:47.256576', 7, true);
ALTER TABLE ONLY public.flyway_schema_history
    ADD CONSTRAINT flyway_schema_history_pk PRIMARY KEY (installed_rank);
CREATE INDEX flyway_schema_history_s_idx ON public.flyway_schema_history USING btree (success);
