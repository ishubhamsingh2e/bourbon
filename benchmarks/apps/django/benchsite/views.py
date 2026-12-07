from django.http import JsonResponse

STATIC_USER = {
    "id": 1001,
    "username": "alice_dev",
    "email": "alice@example.com",
    "role": "member",
    "active": True,
}

def user_view(_request):
    return JsonResponse(STATIC_USER)
