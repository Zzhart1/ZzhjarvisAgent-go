#include<iostream>
#include<stdlib.h>
using namespace std;
int** matrixReshape(int** mat, int matSize, int* matColSize, int r, int c, int* returnSize, int** returnColumnSizes)
{//重塑矩阵
//pdsu-c1
//pdsu-c1
    int m = matSize, n = *matColSize;
    if (m * n != r * c) {
        *returnSize = m;
        return mat;
    }
    int** res = (int**)malloc(r * sizeof(int*));
    for (int i = 0; i < r; i++) {
        res[i] = (int*)malloc(c * sizeof(int));
    }
    int k = 0;
    for (int i = 0; i < m; i++) {
        for (int j = 0; j < n; j++) {
            res[k / c][k % c] = mat[i][j];
            k++;
        }
    }
    *returnSize = r;
    return res;
}
int main()
{
int a[20][20];
int** nums = NULL;
nums = (int**)malloc(sizeof(int*) * 10);
int m, n, r, c;
//输入原始矩阵的大小：\n";
cin >> m >> n;
//输入原始矩阵：\n";
for (int i = 0; i < m; i++)
{
for (int j = 0; j < n; j++)
cin >> a[i][j];
}
for (int i = 0; i < m; i++)
nums[i] = a[i];
//输入重塑矩阵的大小
cin >> r >> c;
int matSize = m;
int* matColSize = &n;
int* returnSize = &r;
int* c1 = &c;
int** returnColumnSizes = &c1;
int** ans = (int**)malloc(r * sizeof(int*));
ans = matrixReshape(nums, matSize, matColSize, r, c, returnSize, returnColumnSizes);
cout << "重塑矩阵为：" << '\n';
if (m * n == r * c)
{
for (int i = 0; i < r; i++)
{
for (int j = 0; j < c; j++)
cout << ans[i][j] << ' ';
cout << '\n';
}
}
else
{
for (int i = 0; i < m; i++)
{
for (int j = 0; j < n; j++)
cout << ans[i][j] << ' ';
cout << '\n';
}
}
}
