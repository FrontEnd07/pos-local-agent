{
    "name": "POS Local Agent",
    "summary": "Durable local-outbox integration for Point of Sale",
    "author": "Local POS Team",
    "version": "20.0.3.0.0",
    "category": "Point of Sale",
    "license": "LGPL-3",
    "depends": ["point_of_sale"],
    "data": [
        "security/ir.access.csv",
        "wizard/agent_enrollment_wizard_views.xml",
    ],
    "assets": {
        "point_of_sale._assets_pos": [
            "pos_local_agent/static/src/app/local_agent_validation.js",
            "pos_local_agent/static/src/app/offline_shifts.js",
            "pos_local_agent/static/src/app/offline_shifts.xml",
        ],
    },
    "installable": True,
    "application": False,
}
