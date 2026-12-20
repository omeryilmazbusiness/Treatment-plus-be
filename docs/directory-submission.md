# Claude Connectors Directory submission kit

Submit at https://claude.ai/directory/manage -> Submit new -> MCP connector (paid Claude plan; Owner on Team/Enterprise).

## Connection
- Server URL: https://www.treatment-plus.com/mcp (OAuth 2.1, DCR, PKCE S256)

## Listing
- Name: Treatment Plus
- One-liner (<=200): Draft and finalize dental treatment plans for your clinic by talking to Claude.
- Description: Treatment Plus lets dental clinic owners create patient treatment plans from a conversation. Claude reads the clinic's treatment catalogue and prices, drafts a plan for a patient (free), finalizes it after explicit confirmation (uses one of the clinic's own plan credits) and creates a patient-facing share link. The connector cannot add, buy or change credits or billing, and has daily caps.
- Documentation URL: https://www.treatment-plus.com/claude
- Privacy policy URL: https://www.treatment-plus.com/privacy
- Support contact: treatmentplus.info@gmail.com
- Icon: https://www.treatment-plus.com/icon.png (square; replace with a 512px logo if available)

## Use cases / examples
1. "Create a treatment plan for Anna Keller from Germany: implants on 36 and 46 and a zirconia crown on 24."
2. "How many plan credits do I have left?"
3. "Finalize the Keller plan and create a link I can send her."
Prerequisite: clinic-owner Treatment Plus account.

## Tools (all have title + annotations)
Read-only: get_account_status, list_treatments, list_plans, get_plan.
Write (non-destructive): create_treatment_plan_draft, create_share_link.
Destructive/uses credit: finalize_treatment_plan (confirm=true required).

## Data handling
Own first-party API; handles patient personal data (not health records beyond treatment plan content): answer honestly in the form.

## Compliance answers
No money/crypto transfer (credits are consumed, never bought or added); no AI media generation; no prompt-injection text in descriptions; no conversation data collected; public docs live.

## Test & launch
Create a clinic-owner test account with sample plans, valid 30+ days, enter credentials ONLY in the portal. Run every tool via MCP Inspector or as a custom connector first.
