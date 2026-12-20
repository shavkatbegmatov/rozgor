-- Allow accounts to declare whether negative balances (credit/overdraft) are expected.
ALTER TABLE accounts
  ADD COLUMN allow_negative BOOLEAN NOT NULL DEFAULT false;

GRANT INSERT (allow_negative) ON accounts TO rozgor_app;
GRANT UPDATE (allow_negative) ON accounts TO rozgor_app;
