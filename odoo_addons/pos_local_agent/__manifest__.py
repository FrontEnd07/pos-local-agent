{
    "name": "POS Local Agent",
    "summary": "Durable local-outbox integration for Point of Sale",
    "author": "Local POS Team",
    "version": "20.0.1.0.0",
    "category": "Point of Sale",
    "license": "LGPL-3",
    "depends": ["point_of_sale"],
    "data": [],
    "assets": {
        "point_of_sale._assets_pos": [
            "pos_local_agent/static/src/app/local_agent_validation.js",
        ],
    },
    "installable": True,
    "application": False,
}
