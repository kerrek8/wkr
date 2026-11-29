using VniroResearch.Infrastructure.Security;

namespace VniroResearch.Tests.Infrastructure;

public class PasswordHasherTests
{
    [Fact]
    public void HashAndVerify_ShouldValidateCorrectPasswordAndRejectWrongPassword()
    {
        var hasher = new BcryptPasswordHasher();
        var hash = hasher.Hash("VniroSecret123!");

        Assert.NotEqual("VniroSecret123!", hash);
        Assert.True(hasher.Verify("VniroSecret123!", hash));
        Assert.False(hasher.Verify("WrongPassword", hash));
    }
}
