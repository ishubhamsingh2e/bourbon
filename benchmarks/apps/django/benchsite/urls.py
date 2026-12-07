from django.urls import path
from benchsite.views import user_view

urlpatterns = [
    path("api/user", user_view),
]
